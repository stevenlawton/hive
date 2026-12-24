const windowNames={five_hour:"5-hour limit",seven_day:"Weekly limit"};
let windows=[];
function ring(percent){
  const box=el("span","ring"+(percent>=80?" high":""));
  box.style.setProperty("--used",percent);
  box.append(el("span",null,String(Math.round(percent))));
  return box;
}
function usageRow(name,percent,note){
  const n=el("div","usageRow"),text=el("div");
  text.append(el("b",null,name),el("div","meta",note));
  n.append(ring(percent),text);
  return n;
}
function renderUsage(){
  const panes=tabs.flatMap(t=>t.panes.filter(p=>p.agent&&p.agent.ctxPct).map(p=>({name:t.id+" · "+(p.agent.title||p.label),percent:p.agent.ctxPct})));
  $("detail").replaceChildren(
    el("div","title","Usage"),
    ...windows.map(w=>usageRow(windowNames[w.kind]||w.kind,w.percent,"resets "+new Date(w.resetsAt).toLocaleString([],{weekday:"short",hour:"2-digit",minute:"2-digit"}))),
    el("div","title","Context used by each Claude"),
    ...panes.sort((a,b)=>b.percent-a.percent).map(p=>usageRow(p.name,p.percent,"of its memory")));
}
async function loadUsage(){
  try{
    const r=await fetch("/api/usage",{cache:"no-store",signal:AbortSignal.timeout(8000)});
    if(r.ok)windows=(await r.json()).windows;
  }catch{}
  const shown=windows.find(w=>w.kind==="five_hour");
  $("usage").hidden=!shown;
  if(shown)$("usage").replaceChildren(ring(shown.percent));
  if(!document.hidden)setTimeout(loadUsage,15000);
}
$("usage").onclick=()=>show({usage:true});
document.addEventListener("visibilitychange",()=>{if(!document.hidden)loadUsage()});
loadUsage();
