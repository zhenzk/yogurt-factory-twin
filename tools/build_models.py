import bpy, math, os
OUT=os.path.expanduser("~/workspace/your_files/yogurt-factory-twin-system/assets/glb")
MATS={}
def mat(name,color,rough=0.5,metal=0.2):
    if name in MATS: return MATS[name]
    m=bpy.data.materials.new(name); m.use_nodes=True
    bsdf=m.node_tree.nodes["Principled BSDF"]
    bsdf.inputs["Base Color"].default_value=(*color,1)
    bsdf.inputs["Roughness"].default_value=rough
    bsdf.inputs["Metallic"].default_value=metal
    MATS[name]=m; return m
STAINLESS=lambda:mat("stainless",(0.72,0.75,0.77),0.34,0.92)
STEEL=lambda:mat("steel",(0.45,0.5,0.54),0.5,0.7)
BLUE=lambda:mat("paint_blue",(0.20,0.34,0.44),0.48,0.22)  # 灰蓝，非亮蓝
WHITE=lambda:mat("paint_white",(0.84,0.86,0.87),0.5,0.1)
DARK=lambda:mat("dark",(0.16,0.18,0.20),0.7,0.3)
RUBBER=lambda:mat("rubber",(0.05,0.05,0.06),0.95,0)
GLASS=lambda:mat("glass",(0.08,0.16,0.22),0.15,0.6)
ORANGE=lambda:mat("paint_orange",(0.52,0.33,0.20),0.55,0.18)
GREEN=lambda:mat("paint_green",(0.25,0.40,0.34),0.55,0.18)
RED=lambda:mat("paint_red",(0.50,0.20,0.17),0.55,0.15)
YELLOW=lambda:mat("safety_yellow",(0.60,0.51,0.26),0.6,0.15)

def clear():
    bpy.ops.object.select_all(action='SELECT'); bpy.ops.object.delete()
def part(name,loc=(0,0,0)):
    # 部件原点=旋转枢轴，子件坐标相对枢轴，避免动画绕地面原点公转
    e=bpy.data.objects.new(name,None); e.location=loc; bpy.context.collection.objects.link(e); return e
def add(parent,obj,material=None):
    if material: obj.data.materials.append(material)
    obj.parent=parent; return obj
def box(parent,name,loc,scale,material,rot=(0,0,0),bevel=0.02):
    bpy.ops.mesh.primitive_cube_add(location=loc,rotation=rot)
    o=bpy.context.object; o.name=name; o.dimensions=scale
    bpy.ops.object.transform_apply(location=False,rotation=False,scale=True)
    if bevel:
        mod=o.modifiers.new("bev","BEVEL"); mod.width=min(bevel,min(scale)/3); mod.segments=2
        bpy.context.view_layer.objects.active=o; bpy.ops.object.modifier_apply(modifier=mod.name)
    return add(parent,o,material)
def cyl(parent,name,loc,r,h,material,rot=(0,0,0),verts=28):
    bpy.ops.mesh.primitive_cylinder_add(radius=r,depth=h,location=loc,rotation=rot,vertices=verts)
    o=bpy.context.object; o.name=name; return add(parent,o,material)
def cone(parent,name,loc,r1,r2,h,material):
    bpy.ops.mesh.primitive_cone_add(radius1=r1,radius2=r2,depth=h,location=loc,vertices=28)
    o=bpy.context.object; o.name=name; return add(parent,o,material)
def torus(parent,name,loc,R,r,material,rot=(0,0,0)):
    bpy.ops.mesh.primitive_torus_add(major_radius=R,minor_radius=r,location=loc,rotation=rot,major_segments=24,minor_segments=10)
    o=bpy.context.object; o.name=name; return add(parent,o,material)
def export(fname):
    bpy.ops.object.select_all(action='SELECT')
    bpy.ops.export_scene.gltf(filepath=os.path.join(OUT,fname),export_format='GLB',use_selection=True)
    print("EXPORT",fname)

# 奶仓 SIL01
clear(); P=part("SIL01_TankBody"); cyl(P,"tank",(0,0,3.1),1.55,4.6,STAINLESS()); cone(P,"top",(0,0,5.85),1.55,0.35,0.9,STAINLESS())
for z in (1.6,3.1,4.6): torus(P,"band",(0,0,z),1.56,0.035,STEEL())
P=part("SIL01_Legs")
for x in(-1.1,1.1):
 for y in(-1.1,1.1): box(P,"leg",(x,y,0.45),(0.16,0.16,0.9),STEEL())
box(P,"skirt",(0,0,0.85),(2.6,2.6,0.18),STEEL())
P=part("SIL01_AgitatorMotor"); cyl(P,"motor",(0,0,6.52),0.27,0.5,STEEL()); box(P,"gear",(0,0,6.2),(0.46,0.46,0.2),DARK()); cyl(P,"cap",(0,0,6.8),0.18,0.08,DARK())
P=part("SIL01_Ladder")
for x in(-0.22,0.22): box(P,"rail",(1.72,x,3.0),(0.05,0.05,5.4),STEEL())
for i in range(13): box(P,"rung",(1.72,0,0.6+i*0.42),(0.05,0.48,0.05),STEEL())
P=part("SIL01_OutletValve"); cyl(P,"pipe",(0,0,0.45),0.14,0.9,STAINLESS()); torus(P,"wheel",(0.32,0,0.75),0.2,0.035,RED(),(0,math.pi/2,0))
P=part("SIL01_LevelGauge"); cyl(P,"glass",(1.15,-1.18,3.1),0.05,3.6,GLASS()); box(P,"scale",(1.28,-1.24,3.1),(0.04,0.12,3.6),WHITE())
export("silo.glb")

# 巴杀 PAS01 板式换热
clear(); P=part("PAS01_Frame"); box(P,"base",(0,0,0.25),(3.4,1.5,0.18),STEEL())
for x in(-1.55,1.55):
 for y in(-0.6,0.6): box(P,"leg",(x,y,0.12),(0.12,0.12,0.25),DARK())
P=part("PAS01_PlatePack")
for i in range(16): box(P,"plate",(-1.05+i*0.13,0,1.35),(0.07,1.15,1.7),STAINLESS() if i%2 else STEEL(),bevel=0.01)
box(P,"press1",(-1.28,0,1.35),(0.18,1.3,1.9),BLUE()); box(P,"press2",(1.18,0,1.35),(0.18,1.3,1.9),BLUE()); box(P,"foot1",(-1.28,0,0.32),(0.3,1.1,0.16),STEEL()); box(P,"foot2",(1.18,0,0.32),(0.3,1.1,0.16),STEEL())
for z in(0.75,1.95): cyl(P,"tie",(0,0.62,z),0.045,2.7,STEEL(),(0,math.pi/2,0))
P=part("PAS01_HoldingTube")
for i in range(3): cyl(P,"tube",(0.2,-0.95,0.75+i*0.42),0.11,2.6,STAINLESS(),(0,math.pi/2,0))
P=part("PAS01_Pump"); cyl(P,"volute",(-1.35,-1.0,0.55),0.34,0.4,BLUE(),(math.pi/2,0,0)); cyl(P,"motor",(-1.35,-1.45,0.55),0.26,0.6,STEEL(),(math.pi/2,0,0))
P=part("PAS01_ControlPanel"); box(P,"cab",(1.65,0.55,1.25),(0.35,0.8,1.7),WHITE()); box(P,"screen",(1.65,0.13,1.55),(0.3,0.04,0.5),GLASS())
P=part("PAS01_Piping")
for x in(-1.28,1.18):
 for z in(0.65,2.05): cyl(P,"port",(x,0.78,z),0.09,0.5,STAINLESS(),(math.pi/2,0,0))
export("pasteurizer.glb")

# 均质 HOM01
clear(); P=part("HOM01_Body"); box(P,"body",(0,0,0.95),(3.0,1.5,1.5),WHITE(),bevel=0.08); box(P,"stripe",(0,-0.77,1.35),(3.02,0.04,0.28),BLUE()); box(P,"skid",(0,0,0.1),(3.2,1.66,0.2),STEEL())
for x in(-1.35,1.35):
 for y in(-0.65,0.65): cyl(P,"foot",(x,y,0.05),0.09,0.1,DARK())
P=part("HOM01_Motor",(-0.7,0,2.02)); cyl(P,"motor",(0,0,0),0.4,1.6,BLUE(),(0,math.pi/2,0))
for i in range(9): cyl(P,"fin",(-0.68+i*0.17,0,0),0.45,0.035,BLUE(),(0,math.pi/2,0))
box(P,"terminal",(0,0,0.48),(0.42,0.34,0.22),DARK()); cyl(P,"fanCover",(0.86,0,0),0.34,0.12,STEEL(),(0,math.pi/2,0))
P=part("HOM01_PumpHead"); box(P,"head",(1.25,0,1.15),(0.7,1.1,1.1),STAINLESS(),bevel=0.05)
for y in(-0.32,0,0.32): cyl(P,"plunger",(1.68,y,1.15),0.11,0.3,STEEL(),(0,math.pi/2,0))
P=part("HOM01_GaugePanel"); box(P,"panel",(0.55,-0.8,1.65),(1.1,0.08,0.55),DARK())
for x in(0.3,0.8): cyl(P,"gauge",(x,-0.86,1.65),0.14,0.05,WHITE(),(math.pi/2,0,0))
P=part("HOM01_Piping"); cyl(P,"in",(1.25,-0.85,0.65),0.12,0.7,STAINLESS(),(math.pi/2,0,0)); cyl(P,"out",(1.25,0.85,1.6),0.12,0.7,STAINLESS(),(math.pi/2,0,0))
export("homogenizer.glb")

# 锅炉 BOI01
clear(); P=part("BOI01_Shell"); cyl(P,"shell",(0,0,1.55),1.25,3.8,mat("boiler_shell",(0.62,0.68,0.72),0.45,0.55),(0,math.pi/2,0),36)
for x in(-1.2,0,1.2): torus(P,"rib",(x,0,1.55),1.26,0.05,STEEL(),(0,math.pi/2,0))
P=part("BOI01_Burner"); box(P,"burner",(2.25,0,1.25),(0.8,1.0,1.1),mat("burner_grey",(0.34,0.36,0.38),0.55,0.35),bevel=0.06); box(P,"face",(2.66,0,1.25),(0.04,0.7,0.8),ORANGE()); cyl(P,"fan",(2.78,0,1.25),0.3,0.22,DARK(),(0,math.pi/2,0))
P=part("BOI01_Chimney"); cyl(P,"stack",(-1.3,0,4.2),0.34,3.2,STEEL()); cyl(P,"cap",(-1.3,0,5.85),0.42,0.18,DARK())
P=part("BOI01_ControlPanel"); box(P,"cab",(1.4,-1.45,1.1),(0.9,0.35,1.7),WHITE()); box(P,"screen",(1.4,-1.65,1.45),(0.6,0.04,0.45),GLASS())
P=part("BOI01_Piping"); cyl(P,"steam",(-0.4,0,3.15),0.14,1.0,STAINLESS()); torus(P,"valve",(-0.4,0.35,3.35),0.2,0.035,RED(),(math.pi/2,0,0))
for x in(-1.3,1.3): box(P,"saddle",(x,0,0.35),(0.5,1.7,0.7),STEEL())
export("boiler.glb")

# 空压 AIR01
clear(); P=part("AIR01_Body"); box(P,"body",(0,0,1.25),(3.2,1.6,2.1),mat("air_body",(0.36,0.44,0.42),0.5,0.25),bevel=0.1)
for i in range(6): box(P,"vent",(-1.15,-0.805,0.85+i*0.22),(1.5,0.02,0.1),DARK(),bevel=0.005)
P=part("AIR01_Motor",(0,0,2.62)); cyl(P,"motor",(0,0,0),0.4,1.55,mat("motor_bluegrey",(0.32,0.42,0.48),0.5,0.4),(0,math.pi/2,0)); box(P,"terminal",(0,0,0.46),(0.4,0.32,0.2),DARK())
P=part("AIR01_Tank"); cyl(P,"tank",(2.35,0,0.95),0.72,1.9,mat("tank_bluegrey",(0.42,0.52,0.58),0.45,0.45),(0,0,0),28); cone(P,"top",(2.35,0,2.05),0.72,0.2,0.35,mat("tank_bluegrey",(0.42,0.52,0.58),0.45,0.45))
for a in(0.6,2.5,4.4): box(P,"tankLeg",(2.35+0.55*math.cos(a),0.55*math.sin(a),0.08),(0.12,0.12,0.16),STEEL())
P=part("AIR01_Fan",(-1.86,0,1.45)); cyl(P,"hub",(0.03,0,0),0.16,0.18,DARK(),(0,math.pi/2,0))
torus(P,"guard",(0,0,0),0.68,0.03,STEEL(),(0,math.pi/2,0)); torus(P,"guard2",(-0.1,0,0),0.45,0.02,STEEL(),(0,math.pi/2,0))
for i in range(3):
    a=i*2*math.pi/3; box(P,"blade",(-0.04,math.cos(a)*0.4,math.sin(a)*0.4),(0.04,0.3,0.58),STEEL(),rot=(a,0,0))
P=part("AIR01_Panel"); box(P,"panel",(1.15,-0.83,1.7),(0.75,0.05,0.55),DARK()); box(P,"screen",(1.15,-0.87,1.75),(0.5,0.03,0.32),GLASS())
export("aircompressor.glb")

# 冷水机 CHL01
clear(); P=part("CHL01_Frame"); box(P,"base",(0,0,0.3),(3.8,1.9,0.25),STEEL()); box(P,"body",(0,0,1.15),(3.6,1.75,1.45),WHITE(),bevel=0.06); box(P,"stripe",(0,-0.9,1.45),(3.62,0.04,0.3),BLUE())
P=part("CHL01_Compressor")
for x in(-1.0,0.1,1.2):
    cyl(P,"comp",(x,0.45,2.25),0.34,0.85,mat("comp_grey",(0.30,0.33,0.36),0.5,0.4)); cyl(P,"compTop",(x,0.45,2.72),0.2,0.12,STEEL())
for fname,fx in (("CHL01_Fan",-0.95),("CHL01_Fan2",0.95)):
    P=part(fname,(fx,-0.45,2.02))
    torus(P,"ring",(0,0,0),0.52,0.05,STEEL()); cyl(P,"hub",(0,0,0.05),0.13,0.12,DARK()); torus(P,"guard",(0,0,0.09),0.34,0.018,STEEL())
    for i in range(3):
        a=i*2*math.pi/3; box(P,"blade",(math.cos(a)*0.27,math.sin(a)*0.27,0.02),(0.52,0.2,0.04),STEEL(),rot=(0,0,a))
P=part("CHL01_Evaporator"); cyl(P,"evap",(-0.25,-1.05,0.8),0.4,2.5,STAINLESS(),(0,math.pi/2,0))
for x in(-1.2,0.7): box(P,"saddle",(x,-1.05,0.32),(0.3,0.7,0.3),STEEL())
P=part("CHL01_Panel"); box(P,"panel",(1.58,-0.92,1.25),(0.5,0.05,0.6),DARK()); box(P,"screen",(1.58,-0.96,1.32),(0.36,0.03,0.36),GLASS())
export("chiller.glb")

# 货车 TRUCK (总览)
clear(); P=part("TRUCK_Cargo"); box(P,"box",(-0.9,0,2.05),(5.6,2.45,2.55),WHITE(),bevel=0.05); box(P,"stripe",(-0.9,-1.24,2.45),(5.62,0.04,0.55),BLUE()); box(P,"stripe2",(-0.9,1.24,2.45),(5.62,0.04,0.55),BLUE())
P=part("TRUCK_Cab"); box(P,"cab",(2.85,0,1.35),(1.9,2.3,1.9),mat("cab_bluegrey",(0.30,0.42,0.52),0.42,0.3),bevel=0.12); box(P,"shield",(3.55,0,1.95),(0.55,2.0,0.85),GLASS(),rot=(0,-0.28,0))
for y in(-1.16,1.16): box(P,"window",(2.95,y,1.85),(1.1,0.04,0.62),GLASS())
box(P,"bumper",(3.9,0,0.62),(0.28,2.25,0.5),DARK())
for y in(-0.82,0.82): box(P,"light",(4.05,y,0.95),(0.06,0.42,0.28),mat("headlight",(0.95,0.9,0.65),0.3,0.2))
P=part("TRUCK_Chassis"); box(P,"frame",(0,0,0.62),(7.6,1.7,0.32),DARK())
P=part("TRUCK_Wheels")
for x in(-2.7,-1.5,2.9):
 for y in(-1.18,1.18):
    cyl(P,"tire",(x,y,0.58),0.58,0.4,RUBBER(),(math.pi/2,0,0),24)
    cyl(P,"hub",(x,y*1.02,0.58),0.3,0.42,STEEL(),(math.pi/2,0,0),18)
export("truck.glb")

# 汽车 CAR (总览)
clear(); P=part("CAR_Body"); box(P,"lower",(0,0,0.62),(4.5,1.85,0.72),mat("car_paint",(0.42,0.47,0.52),0.38,0.5),bevel=0.16)
box(P,"hood",(1.55,0,0.92),(1.5,1.75,0.22),mat("car_paint",(0.42,0.47,0.52),0.38,0.5),rot=(0,-0.08,0),bevel=0.08)
P=part("CAR_Cabin"); box(P,"glass",(-0.25,0,1.28),(2.3,1.68,0.68),GLASS(),bevel=0.14); box(P,"roof",(-0.3,0,1.66),(1.9,1.6,0.1),mat("car_paint",(0.42,0.47,0.52),0.38,0.5),bevel=0.05)
P=part("CAR_Wheels")
for x in(-1.5,1.5):
 for y in(-0.92,0.92):
    cyl(P,"tire",(x,y,0.42),0.42,0.3,RUBBER(),(math.pi/2,0,0),24)
    cyl(P,"hub",(x,y*1.02,0.42),0.23,0.32,STEEL(),(math.pi/2,0,0),16)
P=part("CAR_Lights")
for y in(-0.62,0.62):
    box(P,"head",(2.26,y,0.78),(0.06,0.5,0.2),mat("headlight",(0.95,0.9,0.65),0.3,0.2))
    box(P,"tail",(-2.26,y,0.82),(0.06,0.5,0.18),RED())
for y in(-1.02,1.02): box(P,"mirror",(0.85,y,1.32),(0.28,0.1,0.2),DARK())
export("car.glb")
print("ALL DONE")
