(()=>{
const box=document.getElementById("host");
const gib=n=>n/2**30;
const size=n=>gib(n)<10?gib(n).toFixed(1):Math.round(gib(n));

function meter(label,pct,value){
  const n=document.createElement("div");
  n.className="meter"+(pct>=90?" high":"");
  const name=document.createElement("b"),text=document.createElement("span"),bar=document.createElement("i");
  name.textContent=label;
  text.textContent=value;
  bar.style.setProperty("--fill",(pct||0)+"%");
  n.append(name,text,bar);
  return n;
}
function usage(label,u){
  if(!u)return meter(label,0,"n/a");
  return meter(label,u.total?u.used/u.total*100:0,size(u.used)+" / "+size(u.total)+" GB");
}
function draw(h){
  box.hidden=false;
  box.classList.remove("stale");
  box.title=h.name+" · load "+h.load.toFixed(1)+" on "+h.cores+" threads";
  box.replaceChildren(
    meter("CPU",h.cpu,h.cpu==null?"n/a":h.cpu+"%"),
    usage("RAM",h.ram),
    usage("GPU RAM",h.gpu),
    usage("Disk",h.disk));
}

let timer;
async function poll(){
  clearTimeout(timer);
  try{
    const r=await fetch("/api/host",{cache:"no-store",signal:AbortSignal.timeout(8000)});
    if(!r.ok)throw new Error(r.statusText);
    draw(await r.json());
  }catch{
    box.classList.add("stale");
  }
  if(!document.hidden)timer=setTimeout(poll,5000);
}
document.addEventListener("visibilitychange",()=>{if(!document.hidden)poll()});
poll();
})();
