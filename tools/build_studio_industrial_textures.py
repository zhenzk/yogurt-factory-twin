#!/usr/bin/env python3
"""Original procedural seamless industrial color maps. No image inputs or network.
Requires Python 3, NumPy, Pillow. Color-only JPEG: not physically calibrated PBR.
Default 512px power-of-two, deterministic seeded periodic synthesis.
Usage: python tools/build_studio_industrial_textures.py --deliver /path
"""
import argparse,base64,hashlib,json,math
from pathlib import Path
import numpy as np
from PIL import Image,ImageDraw,ImageFont

PROJECT=Path(__file__).resolve().parents[1]
p=argparse.ArgumentParser(description=__doc__)
p.add_argument("--out",type=Path,default=PROJECT/"assets"/"textures")
p.add_argument("--deliver",type=Path,required=True)
p.add_argument("--size",type=int,choices=(512,1024),default=512)
args=p.parse_args()
N=args.size
args.out.mkdir(parents=True,exist_ok=True)
args.deliver.mkdir(parents=True,exist_ok=True)
Y,X=np.mgrid[0:N,0:N].astype(np.float32)/N
F=np.fft.fftfreq(N)
FY,FX=np.meshgrid(F,F,indexing="ij")

def noise(seed,sx=1,sy=None):
    """Periodic Gaussian-filtered deterministic noise via DFT on a torus."""
    sy=sx if sy is None else sy
    z=np.random.default_rng(seed).standard_normal((N,N))
    k=np.exp(-2*np.pi**2*((FX*sx)**2+(FY*sy)**2))
    a=np.fft.ifft2(np.fft.fft2(z)*k).real
    return ((a-a.mean())/(a.std()+1e-8)).astype(np.float32)

def scales(seed,levels):
    return sum(noise(seed+i,N*sx,N*sy)*amp for i,(sx,sy,amp) in enumerate(levels))

def rgb(base,delta,weights=(1,1,1)):
    return np.array(base,dtype=np.float32)[None,None,:]+delta[:,:,None]*np.array(weights,dtype=np.float32)[None,None,:]

def smooth(a,low,high):
    t=np.clip((a-low)/(high-low),0,1)
    return t*t*(3-2*t)

def wrapgrad(a,axis):
    return (np.roll(a,-1,axis)-np.roll(a,1,axis))*.5

def epoxy(seed,base):
    cloud=scales(seed,[(.07,.07,1.6),(.018,.018,.85),(.0015,.0015,.40)])
    speck=noise(seed+17,.52,.52)
    gran=noise(seed+21,1.0,1.0)
    flecks=np.maximum(0,gran-1.6)*1.8-np.maximum(0,-gran-1.65)*2.7
    return rgb(base,cloud+.7*speck+flecks,(.8,1,.95))

def asphalt():
    large=scales(130,[(.07,.07,3.1),(.015,.015,2.6),(.004,.004,7.3)])
    grit=noise(140,.66);coarse=noise(141,1.60)
    pebbles=smooth(coarse,.30,1.39)*16.0
    dark=smooth(-coarse,.5,1.8)*13.
    granular=(pebbles-dark)+np.clip(grit,-2.5,2.5)*7.8
    return rgb((64,66,65),large+granular,(.99,1,.97))

def concrete():
    mottled=scales(204,[(.13,.13,2.8),(.048,.048,5.4),(.012,.012,3.1),(.004,.004,1.9)])
    fine=noise(209,.55)
    holes=smooth(-noise(210,1.1),1.18,2.16)*15.5
    mineral=smooth(noise(211,.90),1.5,2.4)*5.4
    return rgb((162,163,158),mottled+1.45*fine-holes+mineral,(.97,1,.92))

def brushed():
    # Long horizontal brushes, periodic individual streaks and broad intensity.
    band=noise(310,N*.24,N*.020)*7.4
    lines=noise(311,N*.19,.58)*6.4
    medium=noise(312,N*.055,1.35)*2.1
    grain=noise(313,.55,.55)*1.25
    delta=band+lines+medium+grain+2.7*np.sin(2*np.pi*(2*Y+X))
    return rgb((153,160,163),delta,(.97,1,1.03))

def diamond():
    # Eight-by-eight checker of crisp lozenges. Tile count is even on both axes.
    # A bounded pseudo-height map supplies color-only diffuse/edge shading.
    cells=8
    fx=X*cells;fy=Y*cells
    ix=np.floor(fx).astype(np.int32);iy=np.floor(fy).astype(np.int32)
    localx=fx-ix-.5;localy=fy-iy-.5
    orient=np.where((ix+iy)%2==0,1,-1)
    u=(localx+orient*localy)*(.5**.5)
    v=(-localx+orient*localy)*(.5**.5)
    # Rounded diamond-elliptic silhouette: pointed ends, rounded shoulder.
    d=(np.abs(u)/.345)**1.35+(np.abs(v)/.105)**1.25
    h=1-smooth(d,.56,1.00)
    dx=wrapgrad(h,1);dy=wrapgrad(h,0)
    shade=16*h+160*(-.57*dx-.70*dy)-22*smooth(d,.94,1.22)*(1-smooth(d,1.22,1.48))
    brush=noise(410,N*.12,.68)*4.1+noise(411,.73,.73)*1.55
    return rgb((118,126,130),shade+brush,(.97,1,1.04))

def ribbed():
    # Repeated vertical trapezoid ribs with smooth shoulder shading.
    a=np.abs((X*8+.5)%1-.5)
    h=1-smooth(a,.105,.24)
    bevel=wrapgrad(h,1)
    shade=h*23+bevel*112
    subtle=scales(506,[(.065,.08,2.8),(.012,.07,1.1),(.002,.025,.85)])
    thin=noise(510,.70,N*.055)*.65
    return rgb((111,132,142),shade+subtle+thin,(.95,1,1.08))

def brick():
    rows,cols=8,4
    fy=Y*rows;iy=np.floor(fy).astype(np.int32)
    fx=X*cols+(iy%2)*.5;ix=np.floor(fx).astype(np.int32)%cols
    lx=fx-np.floor(fx);ly=fy-iy
    ex=np.minimum(lx,1-lx)*N/cols;ey=np.minimum(ly,1-ly)*N/rows
    edge=np.minimum(ex,ey)
    # Cement joints approx 4px with gently imperfect edge using periodic noise.
    fuzz=noise(600,1.4)*.35
    mask=smooth(edge+fuzz,2.0,4.2)
    variation=np.random.default_rng(601).uniform(-12,12,(rows,cols)).astype(np.float32)[iy,ix]
    hue=np.random.default_rng(602).uniform(-5,5,(rows,cols)).astype(np.float32)[iy,ix]
    sandy=scales(603,[(.023,.023,3.5),(.006,.006,4.0),(.001,.001,3.0)])
    pores=smooth(-noise(606,.85),1.3,2.3)*9
    brickcol=rgb((139,89,66),variation+sandy-pores,(1.0,.85,.72))
    brickcol[:,:,0]+=hue;brickcol[:,:,1]-=hue*.27
    shadow=(1-smooth(edge,4,7.5))*5
    brickcol-=shadow[:,:,None]
    mortar=rgb((118,119,112),noise(610,.61)*3.0+noise(611,3,3)*2.1)
    return mortar*(1-mask[:,:,None])+brickcol*mask[:,:,None]

items=[
 ("epoxy-gray","Gray epoxy",lambda:epoxy(20,(126,135,141))),
 ("epoxy-green","Green epoxy",lambda:epoxy(80,(69,112,91))),
 ("asphalt-industrial","Industrial asphalt",asphalt),
 ("concrete-fine","Fine concrete",concrete),
 ("diamond-steel","Diamond steel",diamond),
 ("brushed-steel","Brushed steel",brushed),
 ("ribbed-metal","Ribbed painted metal",ribbed),
 ("industrial-brick","Industrial brick",brick),
]

def boundary_stats(a):
    """Compare wrap neighbor steps to internal adjacent steps.
    Periodic sampling has N distinct samples: last and first are adjacent,
    not identical. JPEG re-decoding checks the actual deployable image."""
    f=a.astype(np.float32)
    result={}
    for axis,label in ((1,"X"),(0,"Y")):
        seams=np.abs(np.take(f,0,axis=axis)-np.take(f,-1,axis=axis))
        internal=np.abs(np.diff(f,axis=axis))
        m=float(seams.mean());m0=float(internal.mean())
        p95=float(np.quantile(seams,.95));p95i=float(np.quantile(internal,.95))
        result[label]={"seam_avg":round(m,3),"interior_avg":round(m0,3),
                       "seam_p95":round(p95,3),"interior_p95":round(p95i,3)}
        # Conservative actual-image sanity bounds: no strong isolated border.
        assert m <= max(5,m0*2.5+1.0),(label,m,m0)
        assert p95 <= max(15,p95i*2.8+3.0),(label,p95,p95i)
    return result

font=ImageFont.load_default()
# 2x2 true wrap proof panels (2x2 source tiles, pixel-aligned).
sheet=Image.new("RGB",(1024,1232),(25,36,41))
draw=ImageDraw.Draw(sheet)
draw.text((22,11),"ORIGINAL INDUSTRIAL COLOR MAPS  /  2x2 TILE PROOF",fill=(211,223,226),font=font)
report=[]
for idx,(stem,label,generator) in enumerate(items):
    source=np.uint8(np.clip(np.rint(generator()),0,255))
    pre=boundary_stats(source)
    file=args.out/(stem+".jpg")
    img=Image.fromarray(source,"RGB")
    img.save(file,"JPEG",quality=90,optimize=True,subsampling=0,progressive=False)
    raw=file.read_bytes()
    assert raw[:2]==b"\xff\xd8"
    with Image.open(file) as decoded:
        decoded.load();assert decoded.size==(N,N) and decoded.mode=="RGB"
        actual=np.asarray(decoded).copy()
    post=boundary_stats(actual)
    b64=base64.encodebytes(raw)
    file.with_suffix(".jpg.b64").write_bytes(b64)
    assert base64.b64decode(b64)==raw
    (args.deliver/file.name).write_bytes(raw)
    # Generate displayed 2×2 layout from actual decoded production JPEG.
    # Use square tile crops for undistorted material: 226x226.
    tile=Image.fromarray(actual).resize((135,135),Image.Resampling.LANCZOS)
    col,row=idx%2,idx//2
    bx,by=25+col*504,36+row*298
    # 2x2 square tiled view: 270x270, wider description margin retained.
    for tx in range(2):
        for ty in range(2):sheet.paste(tile,(bx+135*tx,by+135*ty))
    draw.text((bx+285,by+18),label,fill=(222,230,230),font=font)
    draw.text((bx+285,by+37),stem,fill=(160,180,184),font=font)
    draw.text((bx+285,by+60),f"{N}x{N} JPEG",fill=(160,180,184),font=font)
    draw.text((bx+285,by+76),f"{len(raw)/1024:.1f} KiB",fill=(160,180,184),font=font)
    draw.text((bx+285,by+99),"2x2 wrap verified",fill=(132,205,155),font=font)
    report.append({"file":file.name,"label":label,"size_px":[N,N],"bytes":len(raw),
                   "sha256":hashlib.sha256(raw).hexdigest(),"source_boundary":pre,"jpeg_boundary":post,
                   "type":"original procedural color map; not calibrated PBR"})
    print(json.dumps(report[-1],ensure_ascii=False),flush=True)

total=sum(x["bytes"] for x in report)
assert total<1350000,(total,"aggregate budget")
sheet.save(args.deliver/"industrial-textures-2x2-proof.png",optimize=True)
(args.deliver/"verification.json").write_text(json.dumps({"textures":report,"total_bytes":total,
    "origin":"Independent original mathematical synthesis; no external images or dependencies at runtime.",
    "periodicity":"Torus FFT, integer-period ribs/brick/diamonds, actual decoded JPEG seam statistics."},
    ensure_ascii=False,indent=2),encoding="utf-8")
print("VERIFIED aggregate bytes",total)

