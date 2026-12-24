// 多页面导航：总览/各区域车间/后台，注入页眉。
(function(){
  const links=[['index.html','工厂总览'],['workshop.html?id=raw','原料预处理'],
    ['workshop.html?id=fermentation','发酵'],['workshop.html?id=filling','灌装包装'],
    ['workshop.html?id=coldstore','冷库物流'],['workshop.html?id=utility','CIP·动力'],
    ['admin.html','点位后台']];
  const nav=document.createElement('nav');
  nav.style.cssText='display:flex;gap:12px;flex-wrap:wrap';
  nav.innerHTML=links.map(([h,t])=>`<a href="${h}">${t}</a>`).join('');
  const header=document.querySelector('header');
  if(header)header.insertBefore(nav,header.querySelector('.spacer'));
})();
