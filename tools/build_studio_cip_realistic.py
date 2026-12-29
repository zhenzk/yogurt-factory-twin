"""Versioned original CIP derivative, never overwrites historical cip.glb.
Run in Blender 5.2+: --background --factory-startup --python tools/build_studio_cip_realistic.py -- --root <project> [--proof <dir>]
Original project CIP geometry is reused; additions and baked texture are deterministic and generic.
No vendor claims or real installation dimensions. Nine semantic nodes remain unchanged.
"""
import argparse, base64, math, os, random, sys
from pathlib import Path
import bpy
from mathutils import Vector

ap=argparse.ArgumentParser()
ap.add_argument('--root',type=Path,default=Path(__file__).resolve().parents[1])
ap.add_argument('--proof',type=Path)
args=ap.parse_args(sys.argv[sys.argv.index('--')+1:] if '--' in sys.argv else [])
root=args.root.resolve(); source=root/'assets/glb/cip.glb'; dest=source.with_name('cip-realistic.glb')
assert source.resolve()!=dest.resolve()
PARTS=['CIP01_SkidFrame','CIP01_AcidTank','CIP01_AlkaliTank','CIP01_HotWaterTank','CIP01_PlateHeatExchanger','CIP01_PumpSet','CIP01_Piping','CIP01_ValveGroup','CIP01_Instruments']

def load():
    bpy.ops.wm.read_factory_settings(use_empty=True)
    bpy.ops.import_scene.gltf(filepath=str(source))
    assert {o.name for o in bpy.context.scene.objects}==set(PARTS)
def bounds():
    p=[o.matrix_world@Vector(v) for o in bpy.context.scene.objects if o.type=='MESH' for v in o.bound_box]
    return [tuple(round(f(v[i] for v in p),6) for f in (min,max)) for i in range(3)]
def material(name,c,r,m):
    mat=bpy.data.materials.new(name);mat.use_nodes=True
    n=mat.node_tree.nodes.get('Principled BSDF');n.inputs['Base Color'].default_value=(*c,1);n.inputs['Roughness'].default_value=r;n.inputs['Metallic'].default_value=m
    return mat
def tune(name,c,r,m):
    mat=bpy.data.materials[name];n=mat.node_tree.nodes.get('Principled BSDF')
    n.inputs['Base Color'].default_value=(*c,1);n.inputs['Roughness'].default_value=r;n.inputs['Metallic'].default_value=m
    return mat
def set_satin_map(mat):
    # deterministic fine parallel brush marks. Small embedded color map, not external imagery.
    rng=random.Random(14912); size=256
    stripes=[rng.uniform(-.037,.037) for _ in range(size)]
    img=bpy.data.images.new('Studio_original_satin_steel',width=size,height=size,alpha=True)
    pixels=[]
    for y in range(size):
        for x in range(size):
            v=max(.54,min(.74,.655+stripes[x]+.006*math.sin(x*1.8+y*.1)+rng.uniform(-.005,.005)))
            pixels.extend((v,v*1.012,v*1.026,1))
    img.pixels.foreach_set(pixels);img.pack()
    nodes=mat.node_tree.nodes;tex=nodes.new('ShaderNodeTexImage');tex.image=img;tex.interpolation='Linear';tex.extension='REPEAT'
    mat.node_tree.links.new(tex.outputs['Color'],nodes.get('Principled BSDF').inputs['Base Color'])
def attach(part,o,mat):
    o.data.materials.append(mat); additions[part].append(o)
    return o
def cube(part,loc,dim,mat,bevel=.006):
    bpy.ops.mesh.primitive_cube_add(location=loc);o=bpy.context.object;o.dimensions=dim
    bpy.ops.object.transform_apply(location=False,rotation=False,scale=True)
    if bevel:
        md=o.modifiers.new('edge_break','BEVEL');md.width=min(bevel,min(dim)*.25);md.segments=2
        bpy.ops.object.modifier_apply(modifier=md.name)
    return attach(part,o,mat)
def cyl(part,loc,r,depth,mat,rot=(0,0,0),verts=12):
    bpy.ops.mesh.primitive_cylinder_add(vertices=verts,radius=r,depth=depth,location=loc,rotation=rot)
    o=bpy.context.object
    for face in o.data.polygons:face.use_smooth=len(face.vertices)==4
    return attach(part,o,mat)
def ring(part,loc,r,t,mat,rot=(0,0,0)):
    bpy.ops.mesh.primitive_torus_add(major_segments=36,minor_segments=6,major_radius=r,minor_radius=t,location=loc,rotation=rot)
    o=bpy.context.object
    for p in o.data.polygons:p.use_smooth=True
    return attach(part,o,mat)

def render(filepath, resolution=(960,600)):
    # Preview infrastructure is only created after saving GLB; not included in asset.
    scene=bpy.context.scene;scene.render.engine='CYCLES';scene.cycles.samples=16
    scene.cycles.use_denoising=True
    scene.render.resolution_x, scene.render.resolution_y=resolution;scene.render.resolution_percentage=100
    scene.render.image_settings.file_format='PNG';scene.render.filepath=str(filepath)
    scene.world=bpy.data.worlds.new('NeutralStudioWorld');scene.world.use_nodes=True
    scene.world.node_tree.nodes.get('Background').inputs[0].default_value=(.22,.25,.28,1)
    scene.world.node_tree.nodes.get('Background').inputs[1].default_value=.6
    floor=material('proof_floor',(.12,.15,.17),.78,0)
    bpy.ops.mesh.primitive_plane_add(size=200,location=(0,0,.01));bpy.context.object.data.materials.append(floor)
    def area(name,loc,power,size,color):
        d=bpy.data.lights.new(name,'AREA');d.energy=power;d.shape='DISK';d.size=size;d.color=color
        o=bpy.data.objects.new(name,d);scene.collection.objects.link(o);o.location=loc
        o.rotation_euler=((Vector((0,0,1.25))-o.location).to_track_quat('-Z','Y')).to_euler()
    area('Key',(-2,-5,6),1550,5,(.93,.97,1))
    area('Rim',(3,3,4.5),1700,4,(1,.95,.87))
    area('Fill',(4,-2,3),750,3,(.83,.9,1))
    cam=bpy.data.cameras.new('ComparisonCamera');o=bpy.data.objects.new('ComparisonCamera',cam);scene.collection.objects.link(o)
    o.location=(6.7,-8.7,5.4);o.rotation_euler=((Vector((0,0,1.28))-o.location).to_track_quat('-Z','Y')).to_euler()
    cam.type='ORTHO';cam.ortho_scale=6.75;scene.camera=o
    scene.view_settings.view_transform='AgX'
    bpy.ops.render.render(write_still=True)

if args.proof:
    args.proof.mkdir(parents=True,exist_ok=True);load();render(args.proof/'cip-original.png')
load(); old=bounds(); additions={n:[] for n in PARTS}
# The current lightweight Three.js runtime has direct lights but no reflection HDRI.
# Retain a satin stainless appearance with bounded effective metalness rather than
# a black nearly-perfect conductor; this is a display approximation, not an optical spec.
brush=tune('Stainless304_Brushed',(.63,.65,.67),.39,.53);set_satin_map(brush)
clad=tune('Stainless_Cladding',(.65,.68,.70),.46,.54)
frame=tune('Paint_DarkGrey',(.075,.095,.107),.59,.26)
deck=tune('Skid_DeckPlate',(.33,.36,.39),.67,.54)
galv=tune('GalvanizedSteel',(.48,.51,.53),.56,.54)
# Reduce candy-like saturation, preserve distinct colored tank bands and safety cues.
for n,c in [('Band_AcidYellow',(.43,.34,.085)),('Band_AlkaliBlue',(.06,.19,.29)),('Band_HotWaterRed',(.34,.075,.048)),('Paint_SafetyYellow',(.52,.37,.075)),('Paint_ValveRed',(.32,.045,.025)),('Paint_MotorBlueGrey',(.095,.15,.18)),('Paint_MachineWhite',(.68,.71,.72)),('Level_FlapRed',(.51,.075,.06))]:
    tune(n,c,.50,.19)
fast=material('Studio_hygienic_fastener',(.49,.51,.53),.40,.56)
weld=material('Studio_satin_weld_bead',(.53,.55,.57),.50,.53)
gasket=material('Studio_graphite_gasket',(.067,.079,.084),.74,0)
tag=material('Studio_laser_etched_plate',(.27,.31,.33),.58,.48)
# Anchor bolt heads and washers on both longitudinal rails, within the old envelope.
for x in (-2.26,-1.35,-.43,.49,1.41,2.33):
    for y in (-.78,.78):
        cyl(PARTS[0],(x,y,.266),.034,.028,galv,verts=16)
        cyl(PARTS[0],(x,y,.289),.023,.027,fast,verts=6)
# Detailed reinforcement plates at tank bases and discreet fake-free ID plate geometry.
for i,(x,r) in enumerate([(-2,.402),(-1.05,.402),(-.05,.464)],1):
    p=PARTS[i]
    # circumferential satin seams below and above colored identification stripe.
    for z in (1.53,2.10):ring(p,(x,.32,z),r,.009,weld)
    # top flange fasteners, restrained sanitary ring near the existing top cap
    for j in range(8):
        a=j*math.tau/8
        cyl(p,(x+.155*math.cos(a),.32+.155*math.sin(a),2.54 if i<3 else 2.66),.023,.025,fast,verts=6)
    # existing instrument front area gets a thin etched plate and two fixing heads.
    cube(p,(x-.23,-.105,1.35),(.165,.011,.105),tag,.004)
    for dx in (-.063,.063):cyl(p,(x-.23+dx,-.114,1.35),.010,.015,fast,(math.pi/2,0,0))
# Heat exchanger: visible tie-rod nuts at both ends of plate pack.
for x in (.83,1.41):
    for z in (.69,1.57):
        for y in (-.11,.60):
            cyl(PARTS[4],(x,y,z),.038,.045,fast,(math.pi/2,0,0),6)
# Pump mounting baseplates and accessible hex-head bolts.
for x in (.48,1.14,1.68):
    for y in (-.55,-.23):
        cube(PARTS[5],(x,y,.264),(.16,.13,.028),galv,.008)
        for dx in (-.052,.052):cyl(PARTS[5],(x+dx,y,.289),.022,.025,fast,verts=6)
# Support stanchion / clamp detail on pipe manifold, grounded to skid deck.
for x in (-1.67,-.75,.15,1.09,2.05):
    cube(PARTS[6],(x,-.62,.30),(.16,.12,.075),galv,.009)
    cube(PARTS[6],(x,-.62,.48),(.055,.055,.34),clad,.004)
# Panel enclosure bezel fasteners and realistic cable gland row.
for x in (1.51,2.49):
    for z in (1.08,1.76):cyl(PARTS[8],(x,-.733,z),.012,.015,fast,(math.pi/2,0,0))
for i in range(5):
    x=1.51+i*.18
    cyl(PARTS[8],(x,-.53,.42),.029,.05,gasket,verts=12)
    cyl(PARTS[8],(x,-.53,.39),.021,.04,galv,verts=6)
# Join into exactly the original semantic roots. The original active object origin is retained.
for name in PARTS:
    rootpart=bpy.data.objects[name]
    bpy.ops.object.select_all(action='DESELECT')
    for obj in additions[name]:obj.select_set(True)
    rootpart.select_set(True);bpy.context.view_layer.objects.active=rootpart
    if additions[name]:bpy.ops.object.join()
    assert rootpart.name==name
assert set(o.name for o in bpy.context.scene.objects)==set(PARTS), 'semantic roots changed'
new=bounds()
assert all(abs(a-b)<.075 for pair,q in zip(old,new) for a,b in zip(pair,q)), (old,new)
bpy.ops.object.select_all(action='SELECT')
bpy.ops.export_scene.gltf(filepath=str(dest),export_format='GLB',use_selection=True,export_apply=True)
print('VERSIONED CIP',old,new,'size',dest.stat().st_size)
thumbnail=root/'assets/thumbnails/cip-realistic.png';thumbnail.parent.mkdir(exist_ok=True,parents=True)
if args.proof:
    render(args.proof/'cip-realistic.png')
    img=bpy.data.images.load(str(args.proof/'cip-realistic.png'),check_existing=False)
    img.scale(320,200);img.filepath_raw=str(thumbnail);img.file_format='PNG';img.save()
else:
    render(thumbnail,resolution=(320,200))
for p in (dest,thumbnail):
    p.with_name(p.name+'.b64').write_bytes(base64.encodebytes(p.read_bytes()))
