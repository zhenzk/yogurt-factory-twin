"""Generate a generic, original illustrative overhead campus map, NOT real imagery.
Coordinates match the existing teaching sample only; no geolocation, no actual plant.
Uses existing authorized local industrial texture assets; no external fetch.
Usage: python tools/build_illustrative_campus_map.py OUTPUT.png
"""
from pathlib import Path
from PIL import Image, ImageDraw, ImageFilter
import numpy as np
import random, math, sys

ROOT = Path(__file__).resolve().parent.parent
random.seed(29)
rng = np.random.default_rng(29)
X0,Z0 = -65,-40
Wm,Hm,S =124,72,16
W,H=Wm*S,Hm*S
out=Path(sys.argv[1]).resolve() if len(sys.argv)>1 else Path.cwd()/'illustrative-campus.png'
def xy(x,z): return (round((x-X0)*S),round((z-Z0)*S))
def coords(x,z,w,h):return (xy(x,z),xy(x+w,z+h))
def tiled(file,meter,brightness):
    a=Image.open(ROOT/'assets'/'textures'/file).convert('RGB').resize((round(meter*S),)*2,Image.Resampling.LANCZOS)
    # Tile existing seamless local maps consistently; no fabricated source imagery.
    layer=Image.new('RGB',(W,H));d=a.size[0]
    for y in range(0,H,d):
        for x in range(0,W,d):
            layer.paste(a,(x,y))
    v=np.asarray(layer).astype('float32')*brightness
    return Image.fromarray(np.uint8(np.clip(v,0,255)))
def field_noise(w,h,scale):
    a=Image.fromarray(np.uint8(rng.uniform(0,255,(max(2,h//scale),max(2,w//scale))))).resize((w,h),Image.Resampling.BICUBIC)
    return np.asarray(a,dtype='float32')/255-.5
# Natural multi-scale ground tone, lower-saturation dry/green variation, subtle local shadows.
noise=field_noise(W,H,86)*24+field_noise(W,H,22)*12+field_noise(W,H,5)*6+rng.normal(0,2,(H,W))
grass=np.stack([105+noise*1.08,120+noise*.95,89+noise*.80],axis=-1)
im=Image.fromarray(np.uint8(np.clip(grass,0,255)))
asphalt=tiled('asphalt-industrial.jpg',7.1,.9)
concrete=tiled('concrete048-color.jpg',5.5,.94)
curb=tiled('concrete-fine.jpg',3.2,1)
def surface(x,z,w,h,layer):
    x1,y1=xy(x,z);x2,y2=xy(x+w,z+h);a=max(0,x1);b=max(0,y1);c=min(W,x2);d=min(H,y2)
    if c>a and d>b:im.paste(layer.crop((a,b,c,d)),(a,b))
def rect(x,z,w,h,col):ImageDraw.Draw(im).rectangle(coords(x,z,w,h),fill=col)
def line(ps,col,w):ImageDraw.Draw(im).line([xy(*q) for q in ps],fill=col,width=max(1,round(w*S)),joint='curve')
# Low-saturation concrete yard pads; no photographic/duplicated roof under actual 3D assets.
surface(-55,-31,103,49,concrete);surface(-53,-29,99,45,curb)
surface(-65,21,124,8,asphalt);surface(-65,20.1,124,.85,curb);surface(-65,29,124,.8,curb)
for x in range(-64,59,7):rect(x,24.86,3.5,.10,(190,186,149))
for x,z,w,h in [(-54,-29,101,3.4),(-54,-29,3.8,44),(-54,12,101,4),(43,-29,4,45),(-53,-8,99,5.6),(12,-8,6,29)]:
    surface(x-.38,z-.38,w+.76,h+.76,curb);surface(x,z,w,h,asphalt)
pads=[(-48,-24,18,7),(-28,-24,22,12),(-4,-24,23,14),(21,-24,18,12),(-48,1,26,9),(-7,0,16,10)]
for x,z,w,h in pads:
    surface(x-1.05,z-1.05,w+2.1,h+2.1,concrete)
    for a in range(round(x-1),round(x+w+1),4):line([(a,z-1),(a,z+h+1)],(144,147,137),.035)
# Local green beds blend same ground, not stylized filled circles.
grass_img=Image.fromarray(np.uint8(np.clip(grass*.96,0,255)))
for x,z,w,h in [(-19,1,8,9),(-48,-15,18,5),(24,-1,14,9)]:
    surface(x,z,w,h,curb);surface(x+.32,z+.32,w-.64,h-.64,grass_img)
surface(21,0,20,11.6,asphalt)
for x in [21.4+i*2.35 for i in range(9)]:
    line([(x,.35),(x,4.1)],(195,196,184),.08);line([(x,7.6),(x,11.25)],(195,196,184),.08)
line([(21.4,4.1),(40.2,4.1)],(195,196,184),.08);line([(21.4,7.6),(40.2,7.6)],(195,196,184),.08)
for x in [12.3+i*.65 for i in range(9)]:rect(x,-2.3,.31,1.65,(205,204,185))
for x in range(-50,43,6):rect(x,-5.3,2.9,.09,(190,187,167))
for z in range(-25,12,6):rect(-52.1,z,.09,3,(190,187,167))
line([(-55,-31),(48,-31),(48,18),(18,18)],(111,115,107),.12);line([(-55,-31),(-55,18),(11,18)],(111,115,107),.12)
# Sparse normal car silhouettes; neutral roofs/windows; no people or logos.
for x,z,col in [(22.6,2.4,(151,153,151)),(29.7,2.4,(204,205,197)),(36.7,9.4,(74,87,99)),(27.3,9.4,(155,153,144))]:
    shadow=Image.new('RGBA',(W,H));sd=ImageDraw.Draw(shadow);sd.rounded_rectangle(coords(x-.58,z-1.45,1.65,3.8),radius=5,fill=(0,0,0,80));im=Image.alpha_composite(im.convert('RGBA'),shadow.filter(ImageFilter.GaussianBlur(2))).convert('RGB')
    d=ImageDraw.Draw(im);d.rounded_rectangle(coords(x-.78,z-1.8,1.55,3.62),radius=5,fill=col);d.polygon([xy(x-.62,z-.77),xy(x+.62,z-.77),xy(x+.66,z+.55),xy(x-.66,z+.55)],fill=(58,72,77));d.line([xy(x-.55,z-1.52),xy(x+.55,z-1.52)],fill=(180,183,176),width=1)
# Tree canopies: irregular feathered textured crowns, non-uniform tone and individual soft shadows.
trees=[(x,-34+random.uniform(-.7,.7)) for x in range(-54,48,4)]+[(x,19.3+random.uniform(-.35,.35)) for x in range(-52,11,4)]+[(x,19.3) for x in range(20,48,4)]+[(-58,z) for z in range(-26,17,4)]+[(51,z) for z in range(-27,17,4)]+[(-16,3),(-13,7),(-45,-13),(-40,-13),(-35,-13)]
for x,z in trees:
    rad=random.uniform(.8,1.65);n=int(rad*S*2.8);c=n/2
    yy,xx=np.mgrid[:n,:n];dx=(xx-c)/(rad*S);dy=(yy-c)/(rad*S);ang=np.arctan2(dy,dx);dist=np.hypot(dx,dy)
    phase=random.uniform(0,6.28);boundary=.88+.07*np.cos(5*ang+phase)+.09*np.sin(8*ang+phase)+.05*np.cos(13*ang+phase)
    alpha=np.clip((boundary-dist)*8,0,1)
    leaf=field_noise(n,n,7)*32+field_noise(n,n,3)*28+rng.normal(0,6,(n,n))+(-dx-dy)*8
    tree=np.stack([72+leaf,96+leaf,56+leaf*.65,alpha*255],axis=-1);tree=Image.fromarray(np.uint8(np.clip(tree,0,255)),mode='RGBA')
    sh=Image.new('RGBA',(n,n),(40,49,37,0));sh.putalpha(Image.fromarray(np.uint8(alpha*94)).filter(ImageFilter.GaussianBlur(3)))
    cx,cz=xy(x,z);im.paste(sh,(round(cx-c+rad*S*.52),round(cz-c+rad*S*.35)),sh);im.paste(tree,(round(cx-c),round(cz-c)),tree)
# Atmospheric/photographic grain modest and neutral, still a deliberately invented site illustration.
a=np.asarray(im,dtype='float32');v=rng.normal(0,1.5,(H,W,1));im=Image.fromarray(np.uint8(np.clip(a+v,0,255)))
im.save(out,optimize=True)
print(f"Illustrative {Wm}x{Hm}m raster {W}x{H}, no real coordinates: {out}")
