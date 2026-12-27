"""Generate three original industrial-building GLBs in Blender, offline.

Run: blender -b --factory-startup --python-exit-code 1 --python tools/build_studio_buildings.py
Optional: append -- --out PATH for an alternate destination.
Coordinates: Blender Z-up, metres; origin centered on footprint at ground level.
These are generic visual assets, not survey drawings or actual factory geometry.
"""
from pathlib import Path
import argparse
import json
import math
import struct
import sys

import bpy

ROOT = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("--out", type=Path, default=ROOT / "assets" / "glb")
args = parser.parse_args(sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else [])
args.out.mkdir(parents=True, exist_ok=True)

PAL = {
    "wall": ((0.57, 0.64, 0.66), 0.68, 0.16),
    "wall_light": ((0.73, 0.75, 0.73), 0.66, 0.12),
    "roof": ((0.30, 0.40, 0.45), 0.61, 0.32),
    "roof_light": ((0.37, 0.48, 0.52), 0.59, 0.34),
    "seam": ((0.20, 0.30, 0.35), 0.61, 0.38),
    "concrete": ((0.42, 0.44, 0.43), 0.86, 0.02),
    "glass": ((0.07, 0.18, 0.24), 0.19, 0.24),
    "frame": ((0.20, 0.26, 0.28), 0.62, 0.38),
    "door": ((0.38, 0.44, 0.47), 0.70, 0.31),
    "steel": ((0.39, 0.48, 0.51), 0.40, 0.62),
    "dark": ((0.10, 0.14, 0.15), 0.82, 0.08),
    "dock": ((0.23, 0.29, 0.31), 0.91, 0.08),
    "safety": ((0.75, 0.60, 0.17), 0.72, 0.05),
    "energy": ((0.38, 0.52, 0.45), 0.62, 0.28),
}
MATERIALS = {}
for name, (color, rough, metal) in PAL.items():
    m = bpy.data.materials.new("industrial_" + name)
    m.diffuse_color = (*color, 1.0)
    m.use_nodes = True
    p = m.node_tree.nodes.get("Principled BSDF")
    p.inputs["Base Color"].default_value = (*color, 1.0)
    p.inputs["Roughness"].default_value = rough
    p.inputs["Metallic"].default_value = metal
    MATERIALS[name] = m


class Batch:
    """One semantic mesh for each logical assembly; all same-material geometry
    is combined in the exporter, rather than creating hundreds of scene nodes."""
    def __init__(self, root, name):
        self.root, self.name = root, name
        self.vertices, self.faces, self.face_materials = [], [], []

    def shape(self, verts, faces, mat):
        start = len(self.vertices)
        self.vertices.extend(verts)
        self.faces.extend(tuple(start + i for i in f) for f in faces)
        self.face_materials.extend([mat] * len(faces))

    def box(self, x, y, z, sx, sy, sz, mat, rx=0.0):
        c, s = math.cos(rx), math.sin(rx)
        verts = []
        for a, b, d in ((-1,-1,-1),(1,-1,-1),(1,1,-1),(-1,1,-1),
                        (-1,-1,1),(1,-1,1),(1,1,1),(-1,1,1)):
            vx, vy, vz = a*sx/2, b*sy/2, d*sz/2
            verts.append((x+vx, y+c*vy-s*vz, z+s*vy+c*vz))
        self.shape(verts, [(3,2,1,0),(4,5,6,7),(0,1,5,4),
                           (1,2,6,5),(2,3,7,6),(3,0,4,7)], mat)

    def cyl(self, x, y, z, r, h, mat, sides=16):
        verts = [(x+r*math.cos(a*2*math.pi/sides),
                  y+r*math.sin(a*2*math.pi/sides),z+dz)
                 for dz in (-h/2,h/2) for a in range(sides)]
        faces = [tuple(reversed(range(sides))), tuple(range(sides,2*sides))]
        faces += [(i,(i+1)%sides,(i+1)%sides+sides,i+sides) for i in range(sides)]
        self.shape(verts, faces, mat)

    def gable(self, width, depth, wall_h, ridge_h, mat):
        x, y = width/2, depth/2
        verts = [(a,b,c) for a in (-x,x)
                 for b,c in [(-y,wall_h),(y,wall_h),(0,ridge_h)]]
        self.shape(verts, [(0,2,1),(3,4,5),(0,1,4,3),(1,2,5,4),(2,0,3,5)],mat)

    def finish(self):
        if not self.faces:
            return
        mesh = bpy.data.meshes.new(self.name + "_mesh")
        mesh.from_pydata(self.vertices, [], self.faces)
        mesh.update()
        used = list(dict.fromkeys(self.face_materials))
        for mat in used:
            mesh.materials.append(MATERIALS[mat])
        lut = {v:i for i,v in enumerate(used)}
        for poly, material in zip(mesh.polygons, self.face_materials):
            poly.material_index = lut[material]
        obj = bpy.data.objects.new(self.name, mesh)
        bpy.context.collection.objects.link(obj)
        obj.parent = self.root


def create_root(name):
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)
    scene = bpy.context.scene
    scene.unit_settings.system = "METRIC"
    scene.unit_settings.scale_length = 1.0
    root = bpy.data.objects.new(name, None)
    bpy.context.collection.objects.link(root)
    root.location = (0,0,0)
    return root


def envelope(root, w, d, h, color="wall"):
    foundation = Batch(root, "Foundation")
    foundation.box(0,0,.17,w,d,.34,"concrete")
    foundation.finish()
    wall = Batch(root, "ExteriorCladding")
    wall.box(0,0,(h+.34)/2,w-.20,d-.20,h-.34,color)
    # Concrete splash strip protects the lower cladding.
    wall.box(0,0,.73,w-.12,d-.12,.78,"concrete")
    # Narrow cap band above windows provides realistic facade scale.
    wall.box(0,0,h-.21,w-.08,d-.08,.4,"frame")
    for y in (-d/2+.065,d/2-.065):
        for i in range(1,int(w/3)):
            x = -w/2+i*w/int(w/3)
            wall.box(x,y,h*.56,.065,.09,h-.9,"wall_light")
    for x in (-w/2+.065,w/2-.065):
        for i in range(1,int(d/3)):
            y = -d/2+i*d/int(d/3)
            wall.box(x,y,h*.56,.09,.065,h-.9,"wall_light")
    wall.finish()


def pitched_roof(root,w,d,h,ridge,shade="roof",skylights=True):
    r = Batch(root, "StandingSeamRoof")
    r.gable(w-.08,d-.08,h,ridge,shade)
    pitch = math.atan2(ridge-h,d/2)
    span = math.hypot(d/2,ridge-h)
    for sign in (-1,1):
        rx = -sign*pitch
        r.box(0,sign*d/4,(ridge+h)/2+.06,w+.10,span+.09,.20,shade,rx=rx)
        # Raised longitudinal panel seams, aligned with the real sheet fall.
        for i in range(1, int(w/1.65)):
            x = -w/2 + i*w/int(w/1.65)
            r.box(x,sign*d/4,(ridge+h)/2+.18,.075,span,.10,"seam",rx=rx)
        r.box(0,sign*d/2,h+.06,w+.25,.18,.17,"seam")
    r.box(0,0,ridge+.15,w+.22,.30,.16,"roof_light")
    r.finish()
    if skylights:
        s = Batch(root,"RoofSkylights")
        for sign in (-1,1):
            rx=-sign*pitch
            for i in range(3):
                x = (i-1)*w*.26
                y = sign*d*.21
                z = ridge-abs(y)*math.tan(pitch)+.18
                s.box(x,y,z,2.25,1.35,.10,"frame",rx=rx)
                s.box(x,y,z+.06,2.08,1.18,.085,"glass",rx=rx)
        s.finish()


def facade_windows(root,w,d,z,num_back,num_side):
    glazing=Batch(root,"WindowGlazing")
    framing=Batch(root,"WindowFrames")
    for sign,count in [(-1,max(2,num_back-2)),(1,num_back)]:
        for i in range(count):
            x=-w/2 + w*(i+1)/(count+1)
            if sign<0 and abs(x)<w*.13:
                continue
            y=sign*(d/2-.09)
            framing.box(x,y,z,2.18,.19,1.48,"frame")
            glazing.box(x,y+sign*.12,z,2.01,.08,1.30,"glass")
            framing.box(x,y+sign*.17,z,.055,.06,1.30,"frame")
    for sign in (-1,1):
        for i in range(num_side):
            x=sign*(w/2-.09)
            y=-d/2+d*(i+1)/(num_side+1)
            framing.box(x,y,z,.19,2.18,1.48,"frame")
            glazing.box(x+sign*.12,y,z,.08,2.01,1.30,"glass")
            framing.box(x+sign*.17,y,z,.06,.055,1.30,"frame")
    glazing.finish()
    framing.finish()


def front_entrance(root,w,d,door_x,door_w,door_h=3.65):
    b=Batch(root,"ServiceEntrance")
    y=-d/2
    b.box(door_x,y-.04,.34+door_h/2,door_w+.28,.22,door_h+.22,"frame")
    b.box(door_x,y-.18,.34+door_h/2,door_w,.10,door_h,"door")
    for k in range(1,int(door_h/.30)):
        b.box(door_x,y-.24,.34+k*.30,door_w,.035,.035,"frame")
    # Personnel door with contrasting frame, canopy and paired bollards.
    pedx=door_x+door_w/2+1.25
    b.box(pedx,y-.05,1.48,1.12,.20,2.25,"frame")
    b.box(pedx,y-.18,1.48,.94,.08,2.05,"door")
    b.box(pedx+.28,y-.25,1.37,.09,.07,.09,"steel")
    b.box(pedx,y-.47,2.72,1.60,.92,.11,"roof")
    for x in (door_x-door_w/2-.30,door_x+door_w/2+.30):
        b.cyl(x,y-.49,.45,.10,.9,"safety",12)
    b.finish()


def factory():
    w,d,h,ridge = 29.8,21.8,7.1,8.5
    root=create_root("FactoryProductionHall")
    envelope(root,w,d,h)
    pitched_roof(root,w,d,h,ridge)
    facade_windows(root,w,d,4.9,6,4)
    front_entrance(root,w,d,-2.5,4.5)
    # Secondary large service opening at rear.
    b=Batch(root,"RearServiceDoors")
    for x in (-7.5,6.0):
        y=d/2
        b.box(x,y+.01,1.82,3.4,.22,3.15,"frame")
        b.box(x,y+.15,1.82,3.17,.08,2.98,"door")
    b.finish()
    return root


def energy():
    w,d,h=19.7,14.7,5.45
    root=create_root("EnergyUtilityHouse")
    envelope(root,w,d,h,"energy")
    roof=Batch(root,"FlatRoofAndParapet")
    roof.box(0,0,h+.10,w+.12,d+.12,.25,"roof")
    for sign in (-1,1):
        roof.box(0,sign*(d/2-.13),h+.47,w+.12,.24,.55,"wall_light")
        roof.box(sign*(w/2-.13),0,h+.47,.24,d-.05,.55,"wall_light")
    roof.finish()
    facade_windows(root,w,d,3.7,4,3)
    front_entrance(root,w,d,-2.0,3.7,3.3)
    b=Batch(root,"RooftopVentilation")
    for x in (-5.2,0,5.2):
        b.box(x,.75,h+.38,2.5,2.1,.38,"frame")
        b.box(x,.75,h+.85,2.25,1.85,.70,"steel")
        b.cyl(x,.75,h+1.24,.66,.12,"dark",20)
        b.cyl(x,.75,h+1.34,.11,.14,"steel",12)
        for k in range(6):
            b.box(x,-.22,h+.61+k*.085,1.93,.035,.032,"dark")
    b.finish()
    stack=Batch(root,"UtilityExhaustStacks")
    for x in (-7.1,-5.5):
        stack.box(x,3.55,h+.24,.95,.95,.25,"concrete")
        stack.cyl(x,3.55,h+1.32,.30,2.37,"steel",20)
        stack.cyl(x,3.55,h+2.56,.39,.13,"dark",20)
        stack.cyl(x,3.55,h+.54,.39,.13,"frame",16)
    stack.finish()
    louver=Batch(root,"ExteriorUtilityLouvers")
    for x in (-5.9,5.9):
        louver.box(x,-d/2-.02,2.65,2.15,.16,2.72,"frame")
        for k in range(10):
            louver.box(x,-d/2-.13,1.56+k*.235,1.95,.09,.10,"steel")
    louver.finish()
    return root


def warehouse():
    w,d,h,ridge=34.8,22.3,8.0,9.7
    root=create_root("IndustrialWarehouse")
    envelope(root,w,d,h,"wall_light")
    pitched_roof(root,w,d,h,ridge,shade="roof_light",skylights=False)
    facade_windows(root,w,d,6.0,7,5)
    dock=Batch(root,"LoadingDock")
    for x in (-11.7,-3.9,3.9,11.7):
        y=-d/2
        # Realistic dock door, rubber weather seal, recessed loading platform.
        dock.box(x,y-.05,2.1,3.7,.20,3.75,"frame")
        dock.box(x,y-.16,2.1,3.35,.08,3.48,"door")
        for k in range(1,10):
            dock.box(x,y-.215,.40+k*.34,3.30,.04,.045,"frame")
        dock.box(x,y-.38,.48,4.35,.76,.96,"concrete")
        dock.box(x,y-.79,.51,2.9,.18,.50,"dock")
        for sign in (-1,1):
            dock.box(x+sign*1.66,y-.27,1.95,.25,.3,3.30,"dark")
            dock.cyl(x+sign*2.15,y-1.08,.5,.11,1.0,"safety",12)
        dock.box(x,y-.70,4.25,4.35,1.32,.14,"roof")
    dock.finish()
    # Ridge ventilation cowls, non-emissive and not animated.
    vents=Batch(root,"RidgeVentilators")
    for x in (-10.5,0,10.5):
        vents.box(x,0,ridge+.08,1.80,.60,.19,"frame")
        vents.box(x,0,ridge+.20,1.70,.55,.14,"steel")
    vents.finish()
    return root


def export(fn, builder):
    root=builder()
    bpy.ops.object.select_all(action="SELECT")
    bpy.context.view_layer.update()
    from mathutils import Vector
    meshes=[o for o in bpy.context.scene.objects if o.type == "MESH"]
    pts=[o.matrix_world @ Vector(v) for o in meshes for v in o.bound_box]
    lo=[min(v[i] for v in pts) for i in range(3)]
    hi=[max(v[i] for v in pts) for i in range(3)]
    assert abs(lo[2])<1e-5, (fn,lo)
    triangles=0
    for o in meshes:
        o.data.calc_loop_triangles()
        triangles+=len(o.data.loop_triangles)
    assert triangles<12000,(fn,triangles)
    f=args.out / fn
    bpy.ops.export_scene.gltf(filepath=str(f), export_format="GLB",
                              use_selection=True, export_yup=True,
                              export_apply=True)
    with f.open("rb") as glb:
        magic,version,total=struct.unpack("<III",glb.read(12))
        chunk_size,chunk_type=struct.unpack("<II",glb.read(8))
        document=json.loads(glb.read(chunk_size))
    assert magic==0x46546C67 and version==2 and total==f.stat().st_size
    assert chunk_type==0x4E4F534A
    assert total<2*1024*1024
    assert root.name in [node.get("name") for node in document["nodes"]]
    assert all(not img.get("uri") for img in document.get("images",[]))
    print("VERIFIED",json.dumps({"file":fn,"bytes":total,"triangles":triangles,
             "mesh_nodes":len(meshes),"gltf_nodes":len(document["nodes"]),
             "size_m":[round(hi[i]-lo[i],3) for i in range(3)],
             "ground_z":round(lo[2],5)}))


if __name__ == "__main__":
    for fn,builder in [("factorybuilding.glb",factory),
                       ("energybuilding.glb",energy),
                       ("warehousebuilding.glb",warehouse)]:
        export(fn,builder)
