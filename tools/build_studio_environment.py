"""Actual Blender-generated offline lightweight environment assets; generic teaching props.
Run: blender -b --factory-startup --python-exit-code 1 --python tools/build_studio_environment.py -- --deliver /path
Each writes GLB, b64, actual rendered thumbnail PNG/b64, and editable source .blend (delivery only).
No external materials, images, marks, actual location data, or engineering standards.
"""
import argparse,base64,hashlib,json,math,random,struct,sys,time
from pathlib import Path
import bpy
import bmesh
from mathutils import Vector, Matrix

PROJECT=Path(__file__).resolve().parents[1]
p=argparse.ArgumentParser()
p.add_argument("--out",type=Path,default=PROJECT/"assets"/"glb")
p.add_argument("--thumbs",type=Path,default=PROJECT/"assets"/"thumbnails")
p.add_argument("--deliver",type=Path,required=True)
args=p.parse_args(sys.argv[sys.argv.index("--")+1:] if "--" in sys.argv else [])
for p in (args.out,args.thumbs,args.deliver):p.mkdir(parents=True,exist_ok=True)
palette={
 "steel":((.28,.35,.37),.5,.55),
 "charcoal":((.10,.17,.21),.64,.30),
 "signblue":((.095,.28,.34),.56,.19),
 "white":((.90,.92,.89),.62,.05),
 "concrete":((.51,.54,.53),.84,.03),
 "red":((.62,.075,.054),.50,.23),
 "redlight":((.78,.12,.083),.49,.29),
 "dark":((.07,.09,.10),.75,.14),
 "yellow":((.76,.56,.11),.68,.08),
 "trunk":((.23,.135,.075),.92,0),
 "trunklight":((.34,.21,.12),.91,0),
 "leafdark":((.105,.255,.11),.89,0),
 "leafmedium":((.19,.36,.13),.88,0),
 "leaflight":((.27,.43,.16),.91,0),
 "leafolive":((.30,.40,.125),.91,0),
}
mats={}
for key,(rgb,rough,metal) in palette.items():
    m=bpy.data.materials.new("Env_"+key);m.diffuse_color=(*rgb,1);m.use_nodes=True
    n=m.node_tree.nodes.get("Principled BSDF");n.inputs["Base Color"].default_value=(*rgb,1)
    n.inputs["Roughness"].default_value=rough;n.inputs["Metallic"].default_value=metal
    mats[key]=m

def reset(name):
    bpy.ops.object.select_all(action="SELECT");bpy.ops.object.delete(use_global=False)
    s=bpy.context.scene;s.unit_settings.system="METRIC";s.unit_settings.scale_length=1.0
    r=bpy.data.objects.new(name,None);s.collection.objects.link(r)
    r["purpose"]="Original illustrative industrial environment prop, not surveyed or certified"
    return r

class Batch:
    def __init__(self,root,name):
        self.root=root;self.name=name;self.v=[];self.f=[];self.m=[];self.s=[]
    def shape(self,vertices,faces,material,smooth=False):
        pos=len(self.v);self.v.extend([tuple(v) for v in vertices])
        self.f.extend([tuple(pos+i for i in f) for f in faces])
        self.m.extend([material]*len(faces));self.s.extend([smooth]*len(faces))
    def box(self,c,size,m):
        x,y,z=c;w,d,h=size
        v=[(x+a*w/2,y+b*d/2,z+c*h/2) for a,b,c in [(-1,-1,-1),(1,-1,-1),(1,1,-1),(-1,1,-1),(-1,-1,1),(1,-1,1),(1,1,1),(-1,1,1)]]
        self.shape(v,[(3,2,1,0),(4,5,6,7),(0,1,5,4),(1,2,6,5),(2,3,7,6),(3,0,4,7)],m)
    def tube(self,a,b,r1,r2,m,n=16):
        a,b=Vector(a),Vector(b);z=(b-a).normalized();x=z.cross(Vector((0,0,1)))
        if x.length<1e-4:x=z.cross(Vector((0,1,0)))
        x.normalize();y=z.cross(x).normalized()
        v=[center+r*(x*math.cos(2*math.pi*i/n)+y*math.sin(2*math.pi*i/n))
           for center,r in ((a,r1),(b,r2)) for i in range(n)]
        self.shape(v,[(i,(i+1)%n,(i+1)%n+n,i+n) for i in range(n)],m,True)
        self.shape(v,[tuple(reversed(range(n))),tuple(range(n,2*n))],m)
    def horizpoly(self,points,y,thickness,m):
        # solid planar sign glyph in X/Z (no text, brand or real destination)
        v=[(x,y+s*thickness/2,z) for s in (-1,1) for x,z in points];n=len(points)
        self.shape(v,[tuple(range(n-1,-1,-1)),tuple(range(n,2*n))]+
            [(i,(i+1)%n,(i+1)%n+n,i+n) for i in range(n)],m)
    def cluster(self,c,radii,m,seed):
        # Original irregular low-poly volume, local scale + deterministic noise.
        rng=random.Random(seed);bm=bmesh.new()
        bmesh.ops.create_icosphere(bm,subdivisions=2,radius=1)
        bm.verts.ensure_lookup_table();bm.verts.index_update()
        rot=Matrix.Rotation(rng.uniform(-.55,.55),3,"Z")
        v=[]
        for vert in bm.verts:
            q=rot@vert.co;k=1+rng.uniform(-.12,.11)
            v.append((c[0]+q.x*radii[0]*k,c[1]+q.y*radii[1]*k,c[2]+q.z*radii[2]*k))
        f=[tuple(v.index for v in face.verts) for face in bm.faces];bm.free()
        self.shape(v,f,m,False)
    def finish(self):
        if not self.f:return
        me=bpy.data.meshes.new(self.name+"_mesh");me.from_pydata(self.v,[],self.f);me.update()
        used=list(dict.fromkeys(self.m))
        for k in used:me.materials.append(mats[k])
        for face,k,s in zip(me.polygons,self.m,self.s):
            face.material_index=used.index(k);face.use_smooth=s
        o=bpy.data.objects.new(self.name,me);bpy.context.scene.collection.objects.link(o);o.parent=self.root

def sign():
    r=reset("GenericSiteWayfindingSign")
    stand=Batch(r,"BasePadsAndSupportPosts")
    for x in (-.94,.94):
        stand.box((x,0,.06),(.31,.54,.12),"concrete")
        stand.box((x,0,1.22),(.085,.095,2.25),"steel")
        stand.box((x,0,.15),(.17,.19,.045),"charcoal")
    stand.finish()
    b=Batch(r,"UnbrandedDoubleSidedSignPanel")
    b.box((0,0,1.95),(2.48,.135,.88),"charcoal")
    b.box((0,-.076,1.95),(2.38,.032,.78),"signblue")
    b.box((0,.076,1.95),(2.38,.032,.78),"signblue")
    b.box((0,-.096,1.63),(2.27,.009,.046),"white")
    b.box((0,.096,1.63),(2.27,.009,.046),"white")
    for s in (-1,1):
        # paired generic left/right arrow icons: non-location instructional markers.
        for bx,dirx in ((-.68,-1),(.68,1)):
            points=[(bx+dirx*a,z) for a,z in [(-.30,1.94),(.05,1.94),(.05,1.84),(.29,2.03),(.05,2.22),(.05,2.12),(-.30,2.12)]]
            if dirx<0:points.reverse()
            b.horizpoly(points,s*.097,.018,"white")
        b.box((0,s*.095,2.025),(.045,.015,.44),"white")
    b.finish()
    return r

def hydrant():
    r=reset("IllustrativeFireHydrant")
    body=Batch(r,"FlangedHydrantBody")
    body.tube((0,0,.0),(0,0,.095),.30,.30,"red",28)
    body.tube((0,0,.095),(0,0,.18),.235,.225,"redlight",28)
    body.tube((0,0,.18),(0,0,.94),.165,.165,"red",28)
    for z in (.18,.90):
        body.tube((0,0,z),(0,0,z+.045),.221,.221,"redlight",28)
        for i in range(6):
            a=i*math.tau/6
            x,y=.181*math.cos(a),.181*math.sin(a)
            body.tube((x,y,z+.043),(x,y,z+.058),.022,.022,"steel",8)
    body.finish()
    cap=Batch(r,"TopCapAndOperatingStem")
    cap.tube((0,0,.945),(0,0,1.04),.185,.145,"redlight",28)
    cap.tube((0,0,1.04),(0,0,1.13),.065,.065,"steel",12)
    cap.tube((0,0,1.13),(0,0,1.15),.081,.081,"charcoal",8)
    cap.finish()
    outlets=Batch(r,"SideNozzlesAndCaps")
    for sign in (-1,1):
        outlets.tube((sign*.12,0,.64),(sign*.275,0,.64),.098,.098,"red",20)
        outlets.tube((sign*.275,0,.64),(sign*.32,0,.64),.118,.118,"redlight",20)
        outlets.tube((sign*.32,0,.64),(sign*.344,0,.64),.079,.079,"dark",16)
    outlets.tube((0,-.12,.44),(0,-.24,.44),.105,.105,"red",20)
    outlets.tube((0,-.24,.44),(0,-.30,.44),.125,.125,"redlight",24)
    outlets.tube((0,-.30,.44),(0,-.32,.44),.080,.080,"dark",16)
    outlets.finish()
    return r

def tree():
    r=reset("GenericIndustrialParkLandscapeTree")
    tr=Batch(r,"TrunkAndBranchStructure")
    tr.tube((0,0,0),(.045,-.03,1.1),.16,.12,"trunk",12)
    tr.tube((.045,-.03,1.1),(-.05,.03,2.3),.12,.075,"trunklight",12)
    tr.tube((-.05,.03,2.3),(.0,.01,3.2),.075,.035,"trunk",10)
    for a,b,c in [
     ((.01,0,1.45),(-.54,-.21,2.37),(-.88,-.29,3.07)),
     ((.01,0,1.55),(.52,.26,2.43),(.89,.55,3.1)),
     ((-.03,0,1.75),(.15,-.57,2.59),(.18,-.86,3.18)),
     ((-.03,0,1.85),(-.18,.59,2.54),(-.38,.86,3.15)),
     ((-.03,0,2.2),(.57,-.30,2.88),(.82,-.40,3.45)),
    ]:
        tr.tube(a,b,.064,.039,"trunklight",10);tr.tube(b,c,.039,.016,"trunk",8)
    tr.finish()
    leaf=Batch(r,"LayeredIrregularLeafCanopy")
    cl=[
      ((-.69,-.24,2.97),(.75,.68,.74),"leafdark"),
      ((.61,.32,3.03),(.74,.72,.77),"leafmedium"),
      ((-.08,-.64,3.07),(.70,.67,.71),"leafmedium"),
      ((-.30,.64,3.08),(.69,.70,.75),"leafdark"),
      ((.61,-.44,3.43),(.70,.70,.72),"leafolive"),
      ((-.64,.39,3.47),(.73,.65,.69),"leafmedium"),
      ((-.60,-.43,3.60),(.71,.68,.71),"leaflight"),
      ((.59,.39,3.72),(.67,.65,.68),"leaflight"),
      ((0,.03,3.83),(.76,.75,.64),"leafmedium"),
      ((.05,-.37,4.02),(.63,.60,.46),"leaflight"),
      ((-.34,.28,4.06),(.57,.59,.45),"leafolive"),
      ((.42,.02,3.02),(.61,.62,.63),"leafdark"),
      ((-.06,.05,2.73),(.70,.65,.53),"leafdark"),
    ]
    for i,(center,radii,mat) in enumerate(cl):leaf.cluster(center,radii,mat,9173+i)
    leaf.finish();return r

def export(name,builder):
    started=time.monotonic()
    r=builder();s=bpy.context.scene;bpy.context.view_layer.update()
    bpy.context.preferences.filepaths.save_version=0
    objs=[o for o in s.objects if o.type=="MESH"]
    pts=[o.matrix_world@Vector(v) for o in objs for v in o.bound_box]
    lo=[min(v[k] for v in pts) for k in range(3)];hi=[max(v[k] for v in pts) for k in range(3)]
    tris=0
    for o in objs:o.data.calc_loop_triangles();tris+=len(o.data.loop_triangles)
    # Tilted trunk base may have a small below-surface vertex; shift mesh data
    # while keeping root at ground origin and exact Y=0 after glTF conversion.
    if abs(lo[2])>1e-5:
        for o in objs:
            for v in o.data.vertices:v.co.z-=lo[2]
            o.data.update()
        bpy.context.view_layer.update()
        pts=[o.matrix_world@Vector(v) for o in objs for v in o.bound_box]
        lo=[min(v[k] for v in pts) for k in range(3)];hi=[max(v[k] for v in pts) for k in range(3)]
    assert abs(lo[2])<1e-5 and tris<8000,(name,lo,tris)
    f=args.out/(name+".glb")
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.export_scene.gltf(filepath=str(f),export_format="GLB",use_selection=True,
                              export_yup=True,export_apply=True,export_extras=True)
    raw=f.read_bytes();magic,ver,size=struct.unpack_from("<III",raw,0);n,t=struct.unpack_from("<II",raw,12)
    d=json.loads(raw[20:20+n]);assert (magic,ver,size,t)==(0x46546c67,2,len(raw),0x4e4f534a)
    assert size<524288 and not d.get("extensionsRequired") and not d.get("images")
    # Independent actual glTF position stream check, node transforms identity.
    assert all(not any(k in nd for k in ("translation","rotation","scale","matrix")) for nd in d["nodes"])
    bo=20+n+8;_,bt=struct.unpack_from("<II",raw,20+n);assert bt==0x004e4942
    streams=[];tri2=0
    for mesh in d["meshes"]:
        for prim in mesh["primitives"]:
            a=d["accessors"][prim["attributes"]["POSITION"]];v=d["bufferViews"][a["bufferView"]]
            assert a["componentType"]==5126 and a["type"]=="VEC3"
            at=bo+v.get("byteOffset",0)+a.get("byteOffset",0)
            streams.extend(struct.unpack_from("<fff",raw,at+i*v.get("byteStride",12)) for i in range(a["count"]))
            tri2+=d["accessors"][prim["indices"]]["count"]//3
    low=[min(v[k] for v in streams) for k in range(3)];high=[max(v[k] for v in streams) for k in range(3)]
    assert abs(low[1])<1e-5 and tri2==tris
    (f.with_suffix(".glb.b64")).write_bytes(base64.encodebytes(raw))
    (args.deliver/f.name).write_bytes(raw)
    bpy.ops.wm.save_as_mainfile(filepath=str(args.deliver/(name+".blend")))
    # Real rendered thumbnail. Neutral background, camera fitted using model extents.
    bpy.ops.mesh.primitive_plane_add(size=100)
    plane=bpy.context.object;plane.location.z=-.012
    gm=bpy.data.materials.new("QA_Ground_"+name);gm.diffuse_color=(.32,.38,.40,1);plane.data.materials.append(gm)
    center=Vector([(lo[k]+hi[k])/2 for k in range(3)])
    extent=max(hi[k]-lo[k] for k in range(3))
    bpy.ops.object.camera_add(location=center+Vector((1.50,-2.65,1.55))*extent)
    cam=bpy.context.object;cam.rotation_euler=(center-cam.location).to_track_quat("-Z","Y").to_euler()
    cam.data.type="ORTHO";cam.data.ortho_scale=extent*1.78;s.camera=cam
    s.render.engine="BLENDER_WORKBENCH";s.render.resolution_x=360;s.render.resolution_y=225;s.render.resolution_percentage=100
    s.display.shading.light="STUDIO";s.display.shading.color_type="MATERIAL"
    s.display.shading.show_shadows=True;s.display.shading.show_cavity=True;s.display.shading.cavity_type="BOTH"
    s.display.shading.show_specular_highlight=True;s.display.shading.background_type="WORLD";s.world.color=(.12,.15,.17)
    s.render.image_settings.file_format="PNG";s.render.image_settings.color_mode="RGB"
    s.render.filepath=str(args.thumbs/(name+".png"));bpy.ops.render.render(write_still=True)
    png=(args.thumbs/(name+".png")).read_bytes();assert png[:8]==b"\x89PNG\r\n\x1a\n"
    w,h=struct.unpack_from(">II",png,16);assert (w,h)==(360,225)
    (args.thumbs/(name+".png.b64")).write_bytes(base64.encodebytes(png))
    (args.deliver/(name+".png")).write_bytes(png)
    meta={"asset":f.name,"sha256":hashlib.sha256(raw).hexdigest(),"bytes":size,
          "triangles":tris,"mesh_nodes":len(objs),"gltf_nodes":len(d["nodes"]),"blender":bpy.app.version_string,
          "glTF_bounds_xyz_m":[[round(x,5) for x in low],[round(x,5) for x in high]],
          "glTF_size_x_y_z_m":[round(high[k]-low[k],5) for k in range(3)],
          "thumbnail_sha256":hashlib.sha256(png).hexdigest(),"thumbnail_bytes":len(png),
          "time_sec":round(time.monotonic()-started,2)}
    print("VERIFIED",json.dumps(meta),flush=True)
    return meta

report=[export("site-sign",sign),export("firehydrant",hydrant),export("landscapetree",tree)]
(args.deliver/"verification.json").write_text(json.dumps(report,indent=2),encoding="utf-8")

