"""Merge every docs/architecture/diagrams/*.excalidraw into docs/summary/Agentink-Diagrams.excalidraw (a 3-column grid, one title per drawing, ids prefixed so they stay unique). Run: just diagrams-merge"""
import json,glob,os,re,math
import pathlib
ROOT=pathlib.Path(__file__).resolve().parents[1]
D=str(ROOT/'docs/architecture/diagrams')+'/'
OUT=str(ROOT/'docs/summary/Agentink-Diagrams.excalidraw')
names=sorted(glob.glob(D+'*.excalidraw'))
docs=[]
for f in names:
    d=json.load(open(f)); els=[e for e in d['elements'] if not e.get('isDeleted')]
    if not els: continue
    xs=[e['x'] for e in els]; ys=[e['y'] for e in els]
    x2=[e['x']+abs(e.get('width',0)) for e in els]; y2=[e['y']+abs(e.get('height',0)) for e in els]
    docs.append((os.path.basename(f)[:-11],els,d.get('files',{}),min(xs),min(ys),max(x2),max(y2)))
cols=3; gap=200; head=70
# row-wise layout with per-column widths
rows=[docs[i:i+cols] for i in range(0,len(docs),cols)]
out=[];files={};y=0;n=0
for row in rows:
    x=0; rowh=0
    for name,els,fl,x0,y0,x1,y1 in row:
        n+=1; p=f'd{n}_'
        dx=x-x0; dy=y+head-y0
        idmap={e['id']:p+e['id'] for e in els}
        out.append({"id":p+'frame_title',"type":"text","x":x,"y":y,"width":max(300,len(name)*18),"height":40,"angle":0,"strokeColor":"#1971c2","backgroundColor":"transparent","fillStyle":"solid","strokeWidth":2,"strokeStyle":"solid","roughness":1,"opacity":100,"groupIds":[],"frameId":None,"roundness":None,"seed":n,"version":1,"versionNonce":n,"isDeleted":False,"boundElements":None,"updated":1,"link":None,"locked":False,"text":name,"fontSize":32,"fontFamily":1,"textAlign":"left","verticalAlign":"top","containerId":None,"originalText":name,"lineHeight":1.25,"autoResize":True,"baseline":28})
        for e in els:
            e=json.loads(json.dumps(e)); e['id']=idmap[e['id']]
            e['x']+=dx; e['y']+=dy
            e['groupIds']=[p+g for g in e.get('groupIds',[])]
            e['frameId']=None
            if e.get('containerId'): e['containerId']=idmap.get(e['containerId'],e['containerId'])
            if e.get('boundElements'):
                e['boundElements']=[dict(b,id=idmap.get(b['id'],b['id'])) for b in e['boundElements']]
            for k in('startBinding','endBinding'):
                if e.get(k) and e[k].get('elementId'): e[k]=dict(e[k],elementId=idmap.get(e[k]['elementId'],e[k]['elementId']))
            if e.get('fileId'): e['fileId']=p+e['fileId']
            out.append(e)
        for k,v in fl.items(): files[p+k]=dict(v,id=p+k)
        x+=(x1-x0)+gap; rowh=max(rowh,y1-y0)
    y+=rowh+head+gap
os.makedirs(os.path.dirname(OUT),exist_ok=True)
json.dump({"type":"excalidraw","version":2,"source":"agentink","elements":out,"appState":{"viewBackgroundColor":"#ffffff","gridSize":None},"files":files},open(OUT,'w'))
print(len(docs),'diagrams',len(out),'elements',os.path.getsize(OUT)//1024,'KB')
