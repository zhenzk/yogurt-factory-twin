"""Original generic warehouse rack GLB, generated with Blender offline.
Visual teaching fixture, not a certified load-bearing structure or product CAD.
Run: blender -b --factory-startup --python-exit-code 1 --python tools/build_studio_warehouse.py
Output: assets/glb/palletrack.glb. Optional -- --out PATH.
Cardboard color image: local CC0 ambientCG Cardboard002; see provenance document.
"""
import bpy
import argparse, math, json, struct, sys
from pathlib import Path
from mathutils import Vector

ROOT = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("--out", type=Path, default=ROOT/"assets"/"glb")
args=parser.parse_args(sys.argv[sys.argv.index("--")+1:] if "--" in sys.argv else [])
args.out.mkdir(parents=True,exist_ok=True)

bpy.ops.object.select_all(action="SELECT")
bpy.ops.object.delete(use_global=False)
bpy.context.scene.unit_settings.system="METRIC"
bpy.context.scene.unit_settings.scale_length=1

palette={
 "upright":((0.12,0.28,0.34),.56,.35),
 "beam":((.57,.24,.075),.56,.28),
 "steel":((.46,.48,.47),.45,.55),
 "dark":((.065,.082,.083),.8,.1),
 "wood":((.43,.29,.13),.83,.04),
 "wood2":((.58,.40,.19),.82,.02),
 "cardboard":((.57,.37,.17),.92,0),
 "tape":((.57,.44,.23),.72,0),
 "label":((.85,.85,.77),.83,0),
 "guard":((.78,.58,.10),.65,.08),
}
mats={}
for k,(rgb,rough,metal) in palette.items():
    m=bpy.data.materials.new("Warehouse_"+k)
    m.diffuse_color=(*rgb,1)
    m.use_nodes=True
    n=m.node_tree.nodes.get("Principled BSDF")
    n.inputs["Base Color"].default_value=(*rgb,1)
    n.inputs["Roughness"].default_value=rough
    n.inputs["Metallic"].default_value=metal
    mats[k]=m
texpath=ROOT/"assets"/"textures"/"cardboard002-color.jpg"
assert texpath.is_file(), "Missing verified local cardboard color image"
image=bpy.data.images.load(str(texpath),check_existing=True)
assert tuple(image.size)==(1024,1024),image.size[:]
image.pack()
m=mats["cardboard"]
node=m.node_tree.nodes.new("ShaderNodeTexImage")
node.image=image
m.node_tree.links.new(node.outputs["Color"],m.node_tree.nodes.get("Principled BSDF").inputs["Base Color"])

root=bpy.data.objects.new("GenericWarehouseTeachingRack",None)
bpy.context.collection.objects.link(root)

class Batch:
    def __init__(self,name):
        self.name=name;self.v=[];self.f=[];self.m=[]
    def cuboid(self,center,sz,material,axes=None):
        c=Vector(center)
        a,b,d=axes or (Vector((1,0,0)),Vector((0,1,0)),Vector((0,0,1)))
        x,y,z=sz
        points=[c+a*s*x/2+b*t*y/2+d*u*z/2
                for s,t,u in [(-1,-1,-1),(1,-1,-1),(1,1,-1),(-1,1,-1),
                              (-1,-1,1),(1,-1,1),(1,1,1),(-1,1,1)]]
        i=len(self.v);self.v.extend(points)
        self.f.extend([tuple(i+j for j in f) for f in [(3,2,1,0),(4,5,6,7),(0,1,5,4),(1,2,6,5),(2,3,7,6),(3,0,4,7)]])
        self.m.extend([material]*6)
    def rail(self,start,end,sx,sy,material):
        a,b=Vector(start),Vector(end);z=b-a;length=z.length;z.normalize()
        x=z.cross(Vector((0,0,1)))
        if x.length<.0001:x=z.cross(Vector((0,1,0)))
        x.normalize();y=z.cross(x).normalized()
        self.cuboid((a+b)*.5,(sx,sy,length),material,(x,y,z))
    def finish(self):
        if not self.f:return None
        mesh=bpy.data.meshes.new(self.name+"_mesh")
        mesh.from_pydata(self.v,[],self.f);mesh.update()
        used=list(dict.fromkeys(self.m))
        for k in used:mesh.materials.append(mats[k])
        for p,k in zip(mesh.polygons,self.m):p.material_index=used.index(k)
        uv=mesh.uv_layers.new(name="UVMap")
        for p in mesh.polygons:
            for i,loop in enumerate(p.loop_indices):
                # Each box face maps locally, without company branding.
                uv.data[loop].uv=[(0,0),(1,0),(1,1),(0,1)][i]
        o=bpy.data.objects.new(self.name,mesh);bpy.context.collection.objects.link(o);o.parent=root
        return o

# Two clear bays, posts/bracing and cross beams. Simulation dimensions only.
xs=(-2.69,0,2.69)
ys=(-.58,.58)
levels=(.34,1.7,3.06)
frame=Batch("UprightFramesAndBraces")
feet=Batch("BasePlatesAndGuards")
holes=Batch("UprightDetail")
for x in xs:
    for y in ys:
        frame.cuboid((x,y,2.23),(.105,.108,4.46),"upright")
        feet.cuboid((x,y,.029),(.22,.24,.058),"steel")
        for i in range(22):
            z=.53+i*.175
            holes.cuboid((x,y+(.056 if y>0 else -.056),z),(.028,.007,.042),"dark")
        if y<0:
            # A visual bumper, not certified impact protection.
            feet.cuboid((x,y-.045,.16),(.168,.16,.28),"guard")
    for z in (.33,1.69,3.07,4.38):
        frame.rail((x,-.54,z),(x,.54,z),.043,.043,"upright")
    for low,high in ((.42,1.67),(1.74,2.99),(3.06,4.31)):
        frame.rail((x,-.54,low),(x,.54,high),.043,.043,"steel")
frame.finish();feet.finish();holes.finish()

beam=Batch("LoadBeamsAndPalletSupports")
for left,right in zip(xs[:-1],xs[1:]):
    for z in levels:
        for y in ys:
            beam.cuboid(((left+right)/2,y,z),(right-left-.13,.11,.15),"beam")
            for x in (left+.08,right-.08):
                beam.cuboid((x,y,z),(.055,.145,.28),"beam")
        for t in (.16,.36,.64,.84):
            x=left+(right-left)*t
            beam.cuboid((x,0,z+.04),(.060,1.10,.065),"steel")
beam.finish()

wood=Batch("IllustrativeTimberPallets")
carton=Batch("UnbrandedStockCartons")
packing=Batch("CartonTapeAndBlankLabels")
def pallet(cx,cy,z):
    # Overall dimensions 1.200 x 0.800 x 0.144 m (public EPAL nominal
    # envelope reference only; original timber geometry, no EPAL stamp).
    for dy in (-.31,0,.31):
        wood.cuboid((cx,cy+dy,z+.012),(1.20,.18,.024),"wood")
    for dx in (-.48,0,.48):
        for dy in (-.31,0,.31):
            wood.cuboid((cx+dx,cy+dy,z+.064),(.145,.145,.080),"wood2")
    for dy in (-.31,0,.31):
        wood.cuboid((cx,cy+dy,z+.113),(1.20,.16,.018),"wood")
    for dx in (-.48,-.24,0,.24,.48):
        wood.cuboid((cx+dx,cy,z+.133),(.19,.80,.022),"wood2")
def box(cx,cy,z,w,d,h,v):
    carton.cuboid((cx,cy,z+h/2),(w,d,h),"cardboard")
    packing.cuboid((cx,cy,z+h+.002),(.06,d,.004),"tape")
    packing.cuboid((cx,cy-d/2-.003,z+h*.58),(.06,.005,h*.76),"tape")
    if v:
        packing.cuboid((cx+w*.23,cy-d/2-.005,z+h*.58),(.105,.008,.066),"label")

# Nine partially varied pallet loads; three positions left empty to show
# individual beams and storage space. No inferred real inventory quantity.
for level,z in enumerate(levels):
    for bay,(left,right) in enumerate(zip(xs[:-1],xs[1:])):
        for slot in range(2):
            if (level,bay,slot) in ((0,1,1),(1,0,0),(2,1,0)):continue
            cx=left+(right-left)*(.25 if slot==0 else .75)
            base=z+.075
            pallet(cx,0,base)
            top=base+.144
            layers=1 if (level+bay+slot)%3==0 else 2
            h=.36 if layers==2 else .52
            for layer in range(layers):
                for ix in (-1,1):
                    for iy in (-1,1):
                        box(cx+ix*.286,iy*.191,top+layer*h,.55,.365,h-.012,(ix+layer+slot)%2==0)
wood.finish();carton.finish();packing.finish()

objs=[o for o in bpy.context.scene.objects if o.type=="MESH"]
bpy.context.view_layer.update()
allcoords=[o.matrix_world@Vector(v) for o in objs for v in o.bound_box]
lo=[min(v[i] for v in allcoords) for i in range(3)]
hi=[max(v[i] for v in allcoords) for i in range(3)]
tris=0
for o in objs:o.data.calc_loop_triangles();tris+=len(o.data.loop_triangles)
assert abs(lo[2])<1e-5 and tris<=12000,(lo,tris)
f=args.out/"palletrack.glb"
bpy.ops.object.select_all(action="SELECT")
bpy.ops.export_scene.gltf(filepath=str(f),export_format="GLB",use_selection=True,export_yup=True,
                          export_apply=True,export_image_format="JPEG",export_jpeg_quality=85)
with f.open("rb") as fd:
    magic,ver,total=struct.unpack("<III",fd.read(12))
    n,t=struct.unpack("<II",fd.read(8));doc=json.loads(fd.read(n))
assert (magic,ver,total,t)==(0x46546c67,2,f.stat().st_size,0x4e4f534a)
assert total<2*1024*1024 and not doc.get("extensionsRequired")
assert len(doc.get("images",[]))==1 and all("bufferView" in img and "uri" not in img for img in doc["images"])
assert root.name in [n.get("name") for n in doc["nodes"]]
print("VERIFIED",json.dumps({"file":f.name,"bytes":total,"triangles":tris,"mesh_nodes":len(objs),"gltf_nodes":len(doc["nodes"]),"size_m":[round(hi[i]-lo[i],3) for i in range(3)],"ground_z":round(lo[2],5),"image":doc["images"][0]["mimeType"],"image_size":list(image.size)}))
