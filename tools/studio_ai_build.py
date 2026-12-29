"""Trusted Blender worker: build only bounded, validated primitive-based model plans.
No generated Python or shell commands are accepted. Input and output are worker-owned.
"""
import bpy
import json
import math
import os
import re
import sys
from pathlib import Path

MAX_PARTS = 32
MAX_INPUT = 65536
MAX_TRIANGLES = 24000
MAX_BYTES = 8 * 1024 * 1024
SHAPES = {"box", "cylinder", "cone", "sphere"}

def no_duplicates(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key")
        result[key] = value
    return result

def finite(v, lo, hi):
    return type(v) in (int, float) and math.isfinite(v) and lo <= v <= hi

def semantic_name(s):
    return (type(s) is str and 1 <= len(s) <= 80 and s.strip() == s
            and any(c.isalpha() or c.isnumeric() for c in s)
            and all(c.isalpha() or c.isnumeric() or c in " -_()." for c in s))

def validate(p):
    if type(p) is not dict or set(p) != {"name","description","components"}:
        raise ValueError("invalid plan keys")
    if not semantic_name(p["name"]) or type(p["description"]) is not str or len(p["description"]) > 500:
        raise ValueError("invalid name or description")
    if any((ord(c) < 32 or 127 <= ord(c) <= 159) and c not in "\n\t" for c in p["description"]):
        raise ValueError("description control characters")
    parts = p["components"]
    if type(parts) is not list or not 1 <= len(parts) <= MAX_PARTS:
        raise ValueError("invalid component count")
    seen = set()
    lo, hi = [float("inf")] * 3, [float("-inf")] * 3
    for c in parts:
        if type(c) is not dict or set(c) != {"name","shape","size","position","rotationZ","color","roughness","metalness"}:
            raise ValueError("invalid component fields")
        if not semantic_name(c["name"]) or c["name"].lower() in seen:
            raise ValueError("invalid or duplicate component name")
        seen.add(c["name"].lower())
        if c["shape"] not in SHAPES:
            raise ValueError("invalid shape")
        for field, minimum, maximum in (("size",.02,50),("position",-100,100)):
            v = c[field]
            if type(v) is not list or len(v) != 3 or not all(finite(n,minimum,maximum) for n in v):
                raise ValueError("invalid vector")
        if c["position"][2] - c["size"][2] / 2 < -0.000001:
            raise ValueError("below ground")
        if not finite(c["rotationZ"],-360,360) or not finite(c["roughness"],0,1) or not finite(c["metalness"],0,1):
            raise ValueError("invalid rotation/material")
        if type(c["color"]) is not str or not re.fullmatch(r"#[0-9a-fA-F]{6}",c["color"]):
            raise ValueError("invalid color")
        x,y,z = c["size"]; a = math.radians(c["rotationZ"])
        cos, sin = abs(math.cos(a)), abs(math.sin(a))
        half = [(cos*x+sin*y)/2,(sin*x+cos*y)/2,z/2]
        for axis in range(3):
            lo[axis] = min(lo[axis],c["position"][axis]-half[axis])
            hi[axis] = max(hi[axis],c["position"][axis]+half[axis])
    for a,b in zip(lo,hi):
        if not finite(a,-100,100) or not finite(b,-100,100) or not finite(b-a,.02-1e-9,100):
            raise ValueError("invalid model bounds")

def linear(c):
    return c / 12.92 if c <= .04045 else ((c+.055)/1.055)**2.4

def build(src, out):
    if src.name != "plan.json" or out.name != "model.glb" or src.parent != out.parent:
        raise ValueError("invalid workspace paths")
    if src.stat().st_size > MAX_INPUT:
        raise ValueError("plan too large")
    with src.open("r", encoding="utf-8") as stream:
        p = json.load(stream, object_pairs_hook=no_duplicates, parse_constant=lambda _: (_ for _ in ()).throw(ValueError("nonfinite")))
    validate(p)
    bpy.ops.wm.read_factory_settings(use_empty=True)
    scene = bpy.context.scene
    scene.unit_settings.system = "METRIC"
    scene.unit_settings.scale_length = 1
    root = bpy.data.objects.new(p["name"], None)
    scene.collection.objects.link(root)
    triangle_count = 0
    for c in p["components"]:
        shape = c["shape"]
        if shape == "box":
            bpy.ops.mesh.primitive_cube_add(size=2)
        elif shape == "cylinder":
            bpy.ops.mesh.primitive_cylinder_add(vertices=32, radius=1, depth=2)
        elif shape == "cone":
            bpy.ops.mesh.primitive_cone_add(vertices=32, radius1=1, radius2=0, depth=2)
        elif shape == "sphere":
            bpy.ops.mesh.primitive_uv_sphere_add(segments=24,ring_count=12,radius=1)
        obj = bpy.context.object
        obj.name = c["name"]
        obj.data.name = c["name"] + "_mesh"
        obj.parent = root
        obj.scale = tuple(v/2 for v in c["size"])
        bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
        # A deterministic industrial finish, never AI-supplied code. Keep the
        # dimensions, named component and flat cap geometry; only soften
        # manufactured edges and cylindrical/spherical side normals.
        if shape == "box":
            bevel = obj.modifiers.new("industrial_edge_break", "BEVEL")
            bevel.width = min(.008, min(c["size"]) * .025)
            bevel.segments = 2
            bpy.context.view_layer.objects.active = obj
            bpy.ops.object.modifier_apply(modifier=bevel.name)
        elif shape in {"cylinder", "cone"}:
            for face in obj.data.polygons:
                face.use_smooth = abs(face.normal.z) < .9999
        elif shape == "sphere":
            for face in obj.data.polygons:
                face.use_smooth = True
        obj.location = tuple(c["position"])
        obj.rotation_euler[2] = math.radians(c["rotationZ"])
        rgb = tuple(linear(int(c["color"][i:i+2],16)/255) for i in (1,3,5))
        material = bpy.data.materials.new(c["name"] + "_material")
        material.diffuse_color = (*rgb,1)
        material.use_nodes = True
        shader = material.node_tree.nodes.get("Principled BSDF")
        shader.inputs["Base Color"].default_value = (*rgb,1)
        shader.inputs["Roughness"].default_value = c["roughness"]
        shader.inputs["Metallic"].default_value = c["metalness"]
        obj.data.materials.append(material)
        obj.data.calc_loop_triangles()
        triangle_count += len(obj.data.loop_triangles)
        if triangle_count > MAX_TRIANGLES:
            raise ValueError("triangle budget exceeded")
    tmp = out.with_name("model.tmp.glb")
    try:
        result = bpy.ops.export_scene.gltf(filepath=str(tmp), export_format="GLB",
            export_apply=True, export_animations=False, export_cameras=False, export_lights=False,
            export_yup=True)
        if "FINISHED" not in result or not tmp.is_file() or tmp.stat().st_size > MAX_BYTES:
            raise ValueError("GLB export failed or exceeds budget")
        os.replace(tmp, out)
    finally:
        if tmp.exists():
            tmp.unlink()

if __name__ == "__main__":
    args = sys.argv[sys.argv.index("--")+1:]
    if len(args) != 2:
        raise ValueError("expected trusted workspace paths")
    build(Path(args[0]).resolve(), Path(args[1]).resolve())
