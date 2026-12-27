"""Offline generic industrial teaching modules for Digital Factory Studio.

Run Blender (not ordinary CPython):
  blender -b --factory-startup --python-exit-code 1 --python tools/build_studio_equipment.py

Optional arguments: -- --out PATH
Geometry is original visual illustration, not CAD, manufacturer data, hydraulic
design, or surveyed factory geometry. Z-up metres; each root origin is ground centre.
"""
import argparse
import json
import math
import struct
import sys
from pathlib import Path

import bpy
from mathutils import Vector

parser = argparse.ArgumentParser()
parser.add_argument("--out", type=Path, default=Path(__file__).resolve().parents[1] / "assets" / "glb")
args=parser.parse_args(sys.argv[sys.argv.index("--")+1:] if "--" in sys.argv else [])
args.out.mkdir(parents=True, exist_ok=True)

PALETTE = {
    "stainless": ((.69,.73,.75), .27, .72),
    "satin": ((.44,.52,.56), .43, .72),
    "frame": ((.27,.34,.37), .5, .65),
    "motor": ((.14,.29,.33), .55, .32),
    "paint": ((.62,.68,.67), .55, .21),
    "dark": ((.045,.065,.075), .78, .12),
    "glass": ((.045,.13,.16), .18, .25),
    "gauge": ((.85,.88,.84), .4, .08),
    "red": ((.47,.11,.09), .52, .20),
    "blue": ((.12,.29,.49), .5, .18),
    "yellow": ((.76,.57,.12), .63, .08),
}
MATS={}
for name,(rgb,rough,metal) in PALETTE.items():
    mat=bpy.data.materials.new("Teaching_"+name)
    mat.diffuse_color=(*rgb,1)
    mat.use_nodes=True
    node=mat.node_tree.nodes.get("Principled BSDF")
    node.inputs["Base Color"].default_value=(*rgb,1)
    node.inputs["Roughness"].default_value=rough
    node.inputs["Metallic"].default_value=metal
    MATS[name]=mat


def axes(start,end):
    z=(Vector(end)-Vector(start)).normalized()
    x=z.cross(Vector((0,0,1)))
    if x.length < 1e-5:
        x=z.cross(Vector((0,1,0)))
    x.normalize()
    return x,z.cross(x).normalized(),z


class Batch:
    def __init__(self,root,name):
        self.root,self.name=root,name
        self.v,self.f,self.mat,self.smooth=[],[],[],[]

    def shape(self,verts,faces,material,smooth=False):
        i=len(self.v)
        self.v.extend([tuple(v) for v in verts])
        self.f.extend([tuple(i+j for j in face) for face in faces])
        self.mat.extend([material]*len(faces))
        self.smooth.extend([smooth]*len(faces))

    def box(self,center,size,mat):
        cx,cy,cz=center
        sx,sy,sz=size
        verts=[(cx+x*sx/2,cy+y*sy/2,cz+z*sz/2)
               for x,y,z in [(-1,-1,-1),(1,-1,-1),(1,1,-1),(-1,1,-1),
                             (-1,-1,1),(1,-1,1),(1,1,1),(-1,1,1)]]
        self.shape(verts,[(3,2,1,0),(4,5,6,7),(0,1,5,4),(1,2,6,5),(2,3,7,6),(3,0,4,7)],mat)

    def cylinder(self,start,end,r,mat,n=24,r2=None):
        a,b=Vector(start),Vector(end)
        if (b-a).length<.00001:
            return
        x,y,z=axes(a,b)
        verts=[]
        for center,rad in [(a,r),(b,r if r2 is None else r2)]:
            verts.extend([center+rad*(x*math.cos(2*math.pi*i/n)+y*math.sin(2*math.pi*i/n)) for i in range(n)])
        faces=[(i,(i+1)%n,(i+1)%n+n,i+n) for i in range(n)]
        self.shape(verts,faces,mat,True)
        self.shape(verts,[tuple(reversed(range(n))),tuple(range(n,2*n))],mat)

    def ring(self,center,axis,radius,thick,mat,n=24,q=8):
        z=Vector(axis).normalized()
        c=Vector(center)
        x,y,z=axes(c,c+z)
        v=[]
        for i in range(n):
            rad=x*math.cos(i*2*math.pi/n)+y*math.sin(i*2*math.pi/n)
            for j in range(q):
                v.append(c+rad*(radius+thick*math.cos(j*2*math.pi/q))+z*(thick*math.sin(j*2*math.pi/q)))
        f=[(i*q+j,((i+1)%n)*q+j,((i+1)%n)*q+(j+1)%q,i*q+(j+1)%q) for i in range(n) for j in range(q)]
        self.shape(v,f,mat,True)

    def lathe(self,center,profile,mat,n=32):
        cx,cy,cz=center
        verts=[(cx+r*math.cos(2*math.pi*i/n),cy+r*math.sin(2*math.pi*i/n),cz+h)
               for h,r in profile for i in range(n)]
        f=[(k*n+i,k*n+(i+1)%n,(k+1)*n+(i+1)%n,(k+1)*n+i)
           for k in range(len(profile)-1) for i in range(n)]
        self.shape(verts,f,mat,True)
        self.shape(verts,[tuple(reversed(range(n))),tuple((len(profile)-1)*n+i for i in range(n))],mat)

    def pipe(self,coords,r,mat="stainless",n=16):
        # Rounded polyline bends, interpolated locally at each corner; non-CAD visual tube.
        points=[Vector(v) for v in coords]
        rounded=[points[0]]
        for i in range(1,len(points)-1):
            a,b,c=points[i-1:i+2]
            u,v=(a-b),(c-b)
            if u.length<.0001 or v.length<.0001:
                continue
            delta=min(r*2.6,u.length*.28,v.length*.28)
            p0,p2=b+u.normalized()*delta,b+v.normalized()*delta
            for k in range(5):
                t=k/4
                rounded.append((1-t)**2*p0+2*t*(1-t)*b+t*t*p2)
        rounded.append(points[-1])
        path=[rounded[0]]
        for v in rounded[1:]:
            if (v-path[-1]).length>.0001:
                path.append(v)
        verts=[];previous_x=None
        for i,p in enumerate(path):
            tangent=(path[min(len(path)-1,i+1)]-path[max(0,i-1)]).normalized()
            if previous_x is None:
                x,y,z=axes(p,p+tangent)
            else:
                x=previous_x-tangent*previous_x.dot(tangent)
                if x.length<1e-5: x,y,z=axes(p,p+tangent)
                else:
                    x.normalize(); y=tangent.cross(x).normalized()
            previous_x=x
            verts.extend([p+r*(x*math.cos(2*math.pi*j/n)+y*math.sin(2*math.pi*j/n)) for j in range(n)])
        faces=[(i*n+j,i*n+(j+1)%n,(i+1)*n+(j+1)%n,(i+1)*n+j) for i in range(len(path)-1) for j in range(n)]
        self.shape(verts,faces,mat,True)
        self.shape(verts,[tuple(reversed(range(n))),tuple((len(path)-1)*n+i for i in range(n))],mat)

    def flange(self,center,axis,r,material="satin"):
        c,z=Vector(center),Vector(axis).normalized()
        self.cylinder(c-z*.022,c+z*.022,r,material,24)
        self.ring(c+z*.025,z,r*.79,.008,"stainless",24,6)

    def bolts(self, center,axis,r, count=6):
        c,z=Vector(center),Vector(axis).normalized()
        a,b,_=axes(c,c+z)
        for i in range(count):
            p=c+r*(a*math.cos(2*math.pi*i/count)+b*math.sin(2*math.pi*i/count))
            self.cylinder(p-z*.025,p+z*.025,.019,"frame",6)

    def finish(self):
        if not self.f:return
        me=bpy.data.meshes.new(self.name+"_mesh")
        me.from_pydata(self.v,[],self.f);me.update()
        used=list(dict.fromkeys(self.mat))
        for key in used:me.materials.append(MATS[key])
        mat_idx={key:i for i,key in enumerate(used)}
        for poly,key,smooth in zip(me.polygons,self.mat,self.smooth):
            poly.material_index=mat_idx[key];poly.use_smooth=smooth
        o=bpy.data.objects.new(self.name,me)
        bpy.context.collection.objects.link(o);o.parent=self.root


def root(name):
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)
    bpy.context.scene.unit_settings.system="METRIC"
    bpy.context.scene.unit_settings.scale_length=1
    o=bpy.data.objects.new(name,None);bpy.context.collection.objects.link(o)
    return o


def skid(r,w,d):
    b=Batch(r,"WeldedSupportFrame")
    for y in (-d/2+.10,d/2-.10):
        b.box((0,y,.21),(w-.09,.135,.19),"frame")
    for x in (-w/2+.11,0,w/2-.11):
        b.box((x,0,.21),(.14,d-.18,.19),"frame")
    for x in (-w/2+.17,w/2-.17):
        for y in (-d/2+.17,d/2-.17):
            b.box((x,y,.07),(.26,.26,.14),"dark")
            b.box((x,y,.13),(.26,.26,.08),"satin")
    b.box((0,0,.33),(w-.12,d-.16,.08),"satin")
    # Raised channel along edge; no operating precision implied.
    for y in (-d/2+.14,d/2-.14):
        b.box((0,y,.38),(w-.27,.045,.065),"stainless")
    b.finish()


def pump(r,name,x,y,z=.69,scale=1.0):
    # Horizontal motor / centrifugal pump illustration, no manufacturer dimensions.
    b=Batch(r,name+"_PumpAndMotor")
    s=scale
    def p(a,b,c):return (x+a*s,y+b*s,z+c*s)
    b.box(p(.18,0,-.25),(.85*s,.42*s,.13*s),"frame")
    b.cylinder(p(-.11,0,0),p(.58,0,0),.235*s,"motor")
    b.cylinder(p(.58,0,0),p(.68,0,0),.224*s,"frame")
    for i in range(10):
        a=2*math.pi*i/10
        # Motor longitudinal cooling fins parallel to shaft.
        b.cylinder(p(-.04,.229*math.cos(a),.229*math.sin(a)),p(.54,.229*math.cos(a),.229*math.sin(a)),.028*s,"motor",8)
    b.box(p(.30,0,.257),(.27*s,.24*s,.115*s),"frame")
    b.cylinder(p(-.23,0,0),p(-.10,0,0),.16*s,"satin")
    # Broad hygienic front casing, bolted ring and center inlet.
    b.cylinder(p(-.45,0,0),p(-.21,0,0),.29*s,"stainless")
    b.ring(p(-.43,0,0),(1,0,0),.259*s,.023*s,"satin")
    b.cylinder(p(-.67,0,0),p(-.43,0,0),.09*s,"stainless")
    b.cylinder(p(-.33,0,.18),p(-.33,0,.41),.085*s,"stainless")
    b.flange(p(-.64,0,0),(1,0,0),.135*s)
    b.flange(p(-.33,0,.405),(0,0,1),.129*s)
    b.bolts(p(-.45,0,0),(1,0,0),.249*s)
    b.finish()


def control(r,name,x,y,z):
    b=Batch(r,name)
    b.box((x,y,z),(.58,.32,.68),"paint")
    b.box((x,y-.184,z),(.52,.04,.60),"frame")
    b.box((x-.01,y-.211,z+.12),(.35,.016,.19),"glass")
    for dx,c in ((-.15,"red"),(0,"blue"),(.15,"gauge")):
        b.cylinder((x+dx,y-.22,z-.12),(x+dx,y-.246,z-.12),.035,c,14)
    b.box((x,y,z-.65),(.085,.085,.65),"frame")
    b.finish()


def valve(b,center,axis,rad=.07,paint="blue"):
    c,z=Vector(center),Vector(axis).normalized()
    b.cylinder(c-z*.11,c+z*.11,rad*1.3,"stainless")
    for f in (-1,1):b.flange(c+z*f*.095,z,rad*1.63)
    # Stem and handwheel around the stem; generic annotation only.
    stem=Vector((0,0,1))
    if abs(stem.dot(z))>.85:stem=Vector((0,1,0))
    b.cylinder(c+stem*.04,c+stem*.22,rad*.40,"satin",12)
    b.ring(c+stem*.23,stem,.105,.018,paint,18,6)
    b.cylinder(c+stem*.19,c+stem*.25,.035,"frame",12)


def gauge(b,center,stem_to=None):
    x,y,z=center
    b.cylinder((x,y,z-.13 if stem_to is None else stem_to),(x,y,z),.040,"satin",12)
    b.cylinder((x,y+.026,z),(x,y-.045,z),.105,"stainless",24)
    b.cylinder((x,y-.046,z),(x,y-.051,z),.085,"gauge",24)
    b.box((x,y-.054,z+.019),(.012,.008,.071),"dark")
    b.cylinder((x,y-.052,z),(x,y-.060,z),.013,"dark",12)


def sanitary():
    r=root("SanitaryPumpValveSkid")
    skid(r,3.6,2.2)
    for i,y in enumerate((-.52,.52),1):
        pump(r,"P%02d"%i,.20,y)
    manifold=Batch(r,"HygienicManifolds")
    # Suction header; tees meet both pump inlets.
    manifold.pipe([(-1.46,-.98,.68),(-1.46,.96,.68)],.087)
    for y in (-.52,.52):
        manifold.pipe([(-1.46,y,.68),(-.47,y,.69)],.069)
        valve(manifold,(-1.04,y,.69),(1,0,0),.069,"blue")
        manifold.flange((-1.46,y,.68),(1,0,0),.112)
        manifold.pipe([(-.13,y,1.10),(-.13,y,1.51),(.82,y,1.51)],.071)
        valve(manifold,(.31,y,1.51),(1,0,0),.07,"red")
    manifold.pipe([(.82,-.95,1.51),(.82,.93,1.51)],.081)
    for y in (-.95,.93):manifold.flange((.82,y,1.51),(0,1,0),.135)
    for y in (-.52,.52):gauge(manifold,(.82,y,1.75),1.56)
    for x in (-1.46,.82):
        for y in (-.89,.89):
            manifold.box((x,y,.69 if x<0 else .92),(.085,.085,.64 if x<0 else 1.08),"frame")
            manifold.box((x,y,.38),(.25,.19,.08),"frame")
    manifold.finish()
    control(r,"LocalControlPanel",1.43,.55,1.33)
    return r


def vessel(r,name,x,y,radius=0.65):
    b=Batch(r,name+"_StainlessVessel")
    # Smooth dished end-cap approximations plus a vertical shell/weld bands.
    b.lathe((x,y,0),[(.72,.09),(.76,.31),(.83,.52),(.98,radius),(2.36,radius),(2.50,.53),(2.60,.30),(2.64,.09)],"stainless")
    for z in (.99,2.35):
        b.ring((x,y,z),(0,0,1),radius,.023,"satin",32,8)
    for a in (math.pi/4,math.pi*3/4,math.pi*5/4,math.pi*7/4):
        sx=x+.49*math.cos(a);sy=y+.49*math.sin(a)
        b.cylinder((sx,sy,.38),(sx,sy,.98),.067,"satin",16)
        b.box((sx,sy,.385),(.24,.22,.07),"frame")
    b.cylinder((x,y,2.62),(x,y,2.72),.27,"stainless")
    b.ring((x,y,2.72),(0,0,1),.235,.025,"satin")
    b.cylinder((x,y,2.73),(x,y,2.82),.166,"frame")
    b.cylinder((x,y,2.82),(x,y,3.10),.13,"motor")
    b.box((x,y,3.05),(.20,.19,.14),"motor")
    # Side level instrument, visually distinct but not a true sensor.
    b.cylinder((x+.28,y-radius-.03,1.21),(x+.28,y-radius-.03,2.13),.038,"dark",14)
    for z in (1.21,2.13):
        b.cylinder((x+.28,y-radius-.03,z),(x+.28,y-radius+.11,z),.045,"stainless",12)
    b.cylinder((x,y,.58),(x,y,.78),.075,"stainless",16)
    b.flange((x,y,.60),(0,0,1),.113)
    b.finish()


def cip():
    r=root("TwinVesselCIPTeachingSkid")
    skid(r,4.6,2.5)
    vessel(r,"CIPTankA",-1.35,.43,.67)
    vessel(r,"CIPTankB",.28,.43,.67)
    pump(r,"CirculationPump",.50,-.67,.69,.88)
    tube=Batch(r,"CIPVisualSupplyReturnManifold")
    for x in (-1.35,.28):
        tube.pipe([(x,.43,.60),(x,.43,.48),(x,-.85,.48)],.067)
        tube.pipe([(x+.36,.43,2.57),(x+.36,.43,2.83),(x+.36,-.84,2.83),(x+.36,-.84,1.80)],.058)
        valve(tube,(x,-.85,.48),(0,1,0),.06,"red")
        gauge(tube,(x,-.83,2.11),1.85)
    tube.pipe([(-1.92,-.85,.48),(.10,-.85,.48),(.10,-.67,.69)],.074)
    tube.pipe([(.21,-.67,1.05),(.21,-.67,1.80),(-1.82,-.67,1.80),(-1.82,-.84,1.80)],.066)
    tube.pipe([(-1.82,-.84,1.80),(.95,-.84,1.80),(1.56,-.84,1.80)],.069)
    valve(tube,(1.15,-.84,1.80),(1,0,0),.068,"blue")
    for x in (-1.91,1.56):tube.flange((x,-.84,1.8 if x>0 else .48),(1,0,0),.11)
    for x in (-1.95,1.16):
        tube.box((x,-1.03,1.10),(.075,.075,1.47),"frame")
        tube.box((x,-1.03,.39),(.22,.16,.07),"frame")
    tube.finish()
    control(r,"CIPControlCabinet",1.75,.48,1.39)
    return r


def exchanger():
    r=root("PlateHeatExchangerCirculationSkid")
    skid(r,4.0,2.3)
    b=Batch(r,"PlateHeatExchangerPack")
    # Two pressure plates and a repeated visually corrugated stainless pack.
    for x in (-1.38,.39):
        b.box((x,.34,1.29),(.14,1.26,1.72),"motor")
        b.box((x,.34,.49),(.38,1.52,.18),"frame")
    for i in range(21):
        x=-1.27+i*.077
        b.box((x,.34,1.29),(.048,1.10,1.57),"stainless" if i%2 else "satin")
        b.box((x,.34,2.05),(.058,1.15,.085),"frame")
        b.box((x,-.225,1.29),(.063,.045,1.43),"satin")
    for y in (-.27,.95):
        for z in (.67,1.92):
            b.cylinder((-1.60,y,z),(.61,y,z),.055,"stainless",20)
            for x in (-1.61,.59):
                b.cylinder((x-.055,y,z),(x+.055,y,z),.09,"frame",8)
    # Four realistic-scale nozzles, front and back pressure ends.
    for x,sign in ((-1.45,-1),(.46,1)):
        for y,z in ((-.02,.94),(.70,1.64)):
            b.cylinder((x,y,z),(x+.23*sign,y,z),.085,"stainless")
            b.flange((x+.21*sign,y,z),(1,0,0),.137)
            b.bolts((x+.23*sign,y,z),(1,0,0),.108,6)
    b.finish()
    pump(r,"LoopPump",.77,-.64,.69,.93)
    tubes=Batch(r,"ExchangerCirculationPipes")
    tubes.pipe([(-1.68,-.02,.94),(-1.81,-.02,.94),(-1.81,-.73,.94),(-1.81,-.73,1.64),(-1.81,.70,1.64),(-1.68,.70,1.64)],.071)
    tubes.pipe([(.69,-.02,.94),(.92,-.02,.94),(.92,-.64,.94),(.15,-.64,.69)],.065)
    tubes.pipe([(.46,-.64,1.08),(.46,-.64,1.42),(1.48,-.64,1.42)],.071)
    tubes.pipe([(.69,.70,1.64),(1.65,.70,1.64),(1.65,.70,1.98)],.073)
    for x,y,z in ((1.05,-.64,1.42),(1.18,.70,1.64)):
        valve(tubes,(x,y,z),(1,0,0),.071)
        gauge(tubes,(x+.17,y,z+.24),z+.06)
    tubes.flange((1.48,-.64,1.42),(1,0,0),.13)
    tubes.flange((1.65,.70,1.98),(0,0,1),.135)
    tubes.finish()
    control(r,"HeatLoopControlPanel",1.59,.06,1.32)
    return r


def export(name,builder):
    r=builder();bpy.context.view_layer.update();bpy.ops.object.select_all(action="SELECT")
    objs=[o for o in bpy.context.scene.objects if o.type=="MESH"]
    bbox=[o.matrix_world @ Vector(v) for o in objs for v in o.bound_box]
    lo=[min(x[i] for x in bbox) for i in range(3)]
    hi=[max(x[i] for x in bbox) for i in range(3)]
    tris=0
    for o in objs:
        o.data.calc_loop_triangles();tris+=len(o.data.loop_triangles)
    assert abs(lo[2])<.00001, (name,lo)
    assert tris<24000,(name,tris)
    path=args.out/name
    bpy.ops.export_scene.gltf(filepath=str(path),export_format="GLB",
                              use_selection=True,export_yup=True,export_apply=True)
    with path.open("rb") as f:
        magic,version,total=struct.unpack("<III",f.read(12))
        jslen,jstype=struct.unpack("<II",f.read(8))
        doc=json.loads(f.read(jslen))
    assert magic==0x46546C67 and version==2 and total==path.stat().st_size
    assert jstype==0x4E4F534A
    assert total<2*1024*1024,(name,total)
    assert r.name in [n.get("name") for n in doc["nodes"]]
    assert not doc.get("extensionsRequired")
    assert all(not m.get("uri") for m in doc.get("images",[]))
    print("VERIFIED",json.dumps({"file":name,"bytes":total,
        "triangles":tris,"mesh_nodes":len(objs),"gltf_nodes":len(doc["nodes"]),
        "size_m":[round(hi[i]-lo[i],3) for i in range(3)],"ground_z":round(lo[2],5)}))


if __name__=="__main__":
    for filename,builder in [("sanitaryskid.glb",sanitary),("cipdualskid.glb",cip),("platecoolerskid.glb",exchanger)]:
        export(filename,builder)
