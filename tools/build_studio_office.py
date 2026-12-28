"""Three-level original generic industrial park administration building.

Blender-only mesh authoring; not surveyed geometry, CAD, or real factory data.
Run from project root:
  blender -b --factory-startup --python-exit-code 1 --python tools/build_studio_office.py -- --deliver /path/to/delivery
Optional --out: project GLB output. Also writes source .blend and preview in --deliver.
Blender units X/Y plane, Z up; glTF exports the plane X/Z and Y up.
"""
import argparse,base64,hashlib,json,math,struct,sys
from pathlib import Path
import bpy
from mathutils import Vector

PROJECT=Path(__file__).resolve().parents[1]
p=argparse.ArgumentParser()
p.add_argument("--out",type=Path,default=PROJECT/"assets"/"glb")
p.add_argument("--deliver",type=Path,required=True)
args=p.parse_args(sys.argv[sys.argv.index("--")+1:] if "--" in sys.argv else [])
args.out.mkdir(parents=True,exist_ok=True)
args.deliver.mkdir(parents=True,exist_ok=True)

bpy.ops.object.select_all(action="SELECT")
bpy.ops.object.delete(use_global=False)
scene=bpy.context.scene
scene.unit_settings.system="METRIC"
scene.unit_settings.scale_length=1.0
palette={
 "wall":((.66,.69,.67),.71,.08),
 "wall_light":((.78,.80,.78),.71,.05),
 "spandrel":((.35,.43,.45),.66,.25),
 "glass":((.065,.19,.27),.22,.35),
 "glass_light":((.14,.27,.34),.25,.30),
 "mullion":((.17,.23,.25),.56,.45),
 "steel":((.27,.36,.39),.43,.55),
 "roof":((.43,.47,.46),.88,.05),
 "concrete":((.46,.49,.49),.83,.02),
 "entry":((.12,.28,.31),.55,.35),
 "interior":((.73,.72,.67),.82,.03),
}
mats={}
for key,(color,rough,metal) in palette.items():
    mat=bpy.data.materials.new("Office_"+key)
    mat.diffuse_color=(*color,1)
    mat.use_nodes=True
    n=mat.node_tree.nodes.get("Principled BSDF")
    n.inputs["Base Color"].default_value=(*color,1)
    n.inputs["Roughness"].default_value=rough
    n.inputs["Metallic"].default_value=metal
    mats[key]=mat

def empty(name,parent=None):
    o=bpy.data.objects.new(name,None)
    scene.collection.objects.link(o);o.parent=parent
    return o

root=empty("IndustrialPark_Administration_3Floors")
root["model_purpose"]="Generic instructional building; not actual factory"
root["floor_count"]=3
root["floor_height_m"]=4.0
root["nominal_dimensions_m"]=[16.0,10.0,12.0]
root["semantic_origin"]="Plan center and ground level"

class Batch:
    def __init__(self,parent,name):
        self.parent=parent;self.name=name;self.vertices=[];self.faces=[];self.materials=[]
    def box(self,x,y,z,w,d,h,material):
        assert min(w,d,h)>0
        verts=[(x+a*w*.5,y+b*d*.5,z+c*h*.5)
               for a,b,c in ((-1,-1,-1),(1,-1,-1),(1,1,-1),(-1,1,-1),
                             (-1,-1,1),(1,-1,1),(1,1,1),(-1,1,1))]
        q=len(self.vertices);self.vertices.extend(verts)
        self.faces.extend([tuple(q+i for i in f) for f in ((3,2,1,0),(4,5,6,7),(0,1,5,4),(1,2,6,5),(2,3,7,6),(3,0,4,7))])
        self.materials.extend([material]*6)
    def finish(self):
        if not self.faces:return
        m=bpy.data.meshes.new(self.name+"_mesh")
        m.from_pydata(self.vertices,[],self.faces);m.update()
        used=list(dict.fromkeys(self.materials))
        for key in used:m.materials.append(mats[key])
        for face,key in zip(m.polygons,self.materials):face.material_index=used.index(key)
        o=bpy.data.objects.new(self.name,m)
        scene.collection.objects.link(o);o.parent=self.parent
        return o

# Nominal facade footprint 16 × 10 m, three individually named 4 m stories.
# Each story has its own physical slab and exterior panels, not a single solid box.
for i in range(3):
    z=i*4.0
    parent=empty("Floor_%02d"%(i+1),root)
    parent["elevation_m"]=z
    parent["height_m"]=4.0
    parent["floor_label"]=["Ground floor","Second floor","Third floor"][i]
    slab=Batch(parent,"F%02d_StructuralSlab"%(i+1))
    slab.box(0,0,z+.14,15.98,9.98,.28,"concrete")
    slab.box(0,0,z+.294,15.56,9.56,.028,"interior")
    slab.finish()
    frame=Batch(parent,"F%02d_WallAndColumnGrid"%(i+1))
    # Columns at corners connect floors; dark bands visibly express 4m levels.
    for x in (-7.81,7.81):
        for y in (-4.81,4.81):
            frame.box(x,y,z+2.14,.36,.36,3.72,"wall_light")
    # facade spandrel bands, leaving slots for glazing.
    for y in (-4.85,4.85):
        frame.box(0,y,z+3.65,15.5,.28,.68,"wall_light")
        if i!=0 or y>0:
            frame.box(0,y,z+.73,15.5,.28,.85,"wall")
        else:
            # Ground level entry opening between x=-1.5 and x=1.5.
            for sign in (-1,1):
                frame.box(sign*4.64,y,z+.73,6.2,.28,.85,"wall")
        for x in (-7.5,-4.8,-2.4,2.4,4.8,7.5):
            frame.box(x,y,z+2.10,.28,.28,3.30,"wall_light")
        # Recessed darker strip at slab edge.
        frame.box(0,y,z+.25,15.58,.30,.18,"spandrel")
    for x in (-7.85,7.85):
        frame.box(x,0,z+.73,.28,9.45,.85,"wall")
        frame.box(x,0,z+3.65,.28,9.48,.68,"wall_light")
        for y in (-4.55,-2.2,0,2.2,4.55):
            frame.box(x,y,z+2.09,.28,.30,3.29,"wall_light")
        frame.box(x,0,z+.25,.30,9.54,.18,"spandrel")
    frame.finish()

    glass=Batch(parent,"F%02d_WindowPanels"%(i+1))
    glazing=Batch(parent,"F%02d_WindowMullions"%(i+1))
    # Long sides: original repetitive grid, glass panels recessed within frame.
    for sign in (-1,1):
        y=sign*4.92
        # main central bay reserved for visually tall lobby glazing on front GF
        bays=[(-6.1,2.3),(-3.6,2.15),(0,4.3),(3.6,2.15),(6.1,2.3)]
        for bx,bw in bays:
            if i==0 and sign<0 and bx==0:
                continue
            glass.box(bx,y,z+2.22,bw,.055,2.0,"glass" if bx else "glass_light")
            for x in (bx-bw/2,bx,bx+bw/2):
                glazing.box(x,y+sign*.04,z+2.22,.06,.07,2.05,"mullion")
            for hh in (1.19,2.22,3.25):
                glazing.box(bx,y+sign*.04,z+hh,bw+.05,.07,.055,"mullion")
        # sides: four primary glazing bays.
        x=sign*7.92
        for yy in (-3.4,-1.1,1.1,3.4):
            glass.box(x,yy,z+2.22,.055,1.90,2.0,"glass")
            for y in (yy-.95,yy,yy+.95):
                glazing.box(x+sign*.04,y,z+2.22,.07,.06,2.05,"mullion")
            for hh in (1.19,3.25):
                glazing.box(x+sign*.04,yy,z+hh,.07,1.95,.055,"mullion")
    glass.finish();glazing.finish()

# Lobby entrance with full-height glazing, two door leaves, flush canopy
# inside the nominal building footprint; no fictional signage.
entrance=empty("MainEntrance_Lobby",root)
b=Batch(entrance,"EntranceRecessAndGlazing")
b.box(0,-4.89,1.65,4.28,.07,2.70,"glass_light")
for x in (-2.04,-1.23,0,1.23,2.04):
    b.box(x,-4.95,1.65,.075,.09,2.76,"entry")
for z in (.30,2.55,3.02):
    b.box(0,-4.95,z,4.32,.09,.08,"entry")
for x in (-.60,.60):
    b.box(x,-4.987,1.35,1.10,.025,2.08,"glass")
    b.box(x+(.43 if x<0 else -.43),-4.97,1.20,.045,.065,.42,"steel")
b.box(0,-4.53,3.18,4.65,.89,.16,"entry")
b.finish()

roof=empty("Roof_Parapet_12m",root)
b=Batch(roof,"RoofSlabAndParapet")
# Keep top exactly 12m for the three 4m modeled levels.
b.box(0,0,11.54,15.94,9.94,.16,"roof")
for y in (-4.86,4.86):
    b.box(0,y,11.83,15.94,.25,.34,"wall_light")
for x in (-7.86,7.86):
    b.box(x,0,11.83,.25,9.46,.34,"wall_light")
b.finish()

# Lightweight prototype interior stair core partitions for semantic editing.
# These walls do not claim actual fire/egress engineering or room layout.
for i in range(3):
    group=scene.objects.get("Floor_%02d"%(i+1))
    inter=Batch(group,"F%02d_GenericInteriorCore"%(i+1))
    inter.box(4.9,2.6,4*i+1.93,.16,3.3,3.28,"interior")
    inter.box(6.14,.99,4*i+1.93,2.48,.16,3.28,"interior")
    inter.finish()

bpy.context.view_layer.update()
mesh_objects=[o for o in scene.objects if o.type=="MESH"]
bounds=[o.matrix_world@Vector(v) for o in mesh_objects for v in o.bound_box]
lo=[min(v[k] for v in bounds) for k in range(3)]
hi=[max(v[k] for v in bounds) for k in range(3)]
tris=0
for o in mesh_objects:o.data.calc_loop_triangles();tris+=len(o.data.loop_triangles)
assert abs(lo[2])<1e-5 and abs(hi[2]-12.0)<1e-4,(lo,hi)
assert tris<10000,tris
# Export selected geometry and semantic empties only.
bpy.ops.object.select_all(action="SELECT")
f=args.out/"officebuilding.glb"
bpy.ops.export_scene.gltf(filepath=str(f),export_format="GLB",use_selection=True,
    export_yup=True,export_apply=True,export_extras=True)
with f.open("rb") as file:
    magic,version,total=struct.unpack("<III",file.read(12))
    size,chunk=struct.unpack("<II",file.read(8))
    doc=json.loads(file.read(size))
assert magic==0x46546c67 and version==2 and total==f.stat().st_size
assert chunk==0x4e4f534a and total<524288 and not doc.get("extensionsRequired")
assert all(not x.get("uri") for x in doc.get("images",[]))
names={x.get("name") for x in doc["nodes"]}
assert {"Floor_01","Floor_02","Floor_03","IndustrialPark_Administration_3Floors"}<=names
sha=hashlib.sha256(f.read_bytes()).hexdigest()
meta={"Blender":bpy.app.version_string,"asset":f.name,"sha256":sha,"bytes":total,
      "triangles":tris,"mesh_nodes":len(mesh_objects),"gltf_nodes":len(doc["nodes"]),
      "blender_bounds_xyz_m":[[round(x,4) for x in lo],[round(x,4) for x in hi]],
      "size_xyz_m":[round(hi[k]-lo[k],4) for k in range(3)],
      "glTF_axes":"X/Z ground, Y up","floor_height_m":4,"floor_base_y_m":[0,4,8],"top_y_m":12}
print("VERIFIED",json.dumps(meta))
(f.with_suffix(".glb.b64")).write_bytes(base64.encodebytes(f.read_bytes()))
(args.deliver/"officebuilding.glb").write_bytes(f.read_bytes())
(args.deliver/"verification.json").write_text(json.dumps(meta,indent=2),encoding="utf-8")
# Save clean editable geometry source first (no camera/ground in model).
bpy.ops.wm.save_as_mainfile(filepath=str(args.deliver/"officebuilding.blend"))

# Actual headless rendered preview, never included in GLB or saved source.
bpy.ops.mesh.primitive_plane_add(size=140)
ground=bpy.context.object;ground.location.z=-.016
ground_mat=bpy.data.materials.new("PreviewGround");ground_mat.diffuse_color=(.45,.49,.49,1)
ground.data.materials.append(ground_mat)
bpy.ops.object.camera_add(location=(24,-31,22))
cam=bpy.context.object;cam.rotation_euler=(Vector((0,0,5.65))-cam.location).to_track_quat("-Z","Y").to_euler()
cam.data.type="ORTHO";cam.data.ortho_scale=24.5;scene.camera=cam
scene.render.engine="BLENDER_WORKBENCH"
scene.render.resolution_x=1200;scene.render.resolution_y=950;scene.render.resolution_percentage=100
scene.display.shading.light="STUDIO";scene.display.shading.color_type="MATERIAL"
scene.display.shading.show_shadows=True;scene.display.shading.show_cavity=True
scene.display.shading.cavity_type="BOTH";scene.display.shading.show_specular_highlight=True
scene.display.shading.background_type="WORLD";scene.world.color=(.15,.17,.18)
scene.render.image_settings.file_format="PNG"
scene.render.filepath=str(args.deliver/"officebuilding-preview.png")
bpy.ops.render.render(write_still=True)

