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

// 大屏模式 ?screen=1：藏页眉面板，点任意处真全屏，左上返回首页
(function(){if(new URLSearchParams(location.search).get('screen')!=='1')return;
document.body.classList.add('screen-mode');
const st=document.createElement('style');st.textContent='body.screen-mode header,body.screen-mode .panel,body.screen-mode #kpiBand{display:none!important}body.screen-mode #app{position:fixed;inset:0}';document.head.append(st);
const back=document.createElement('a');back.href='/platform.html';back.textContent='← 我的工厂';back.style.cssText='position:fixed;left:16px;top:14px;z-index:70;background:rgba(255,255,255,.92);color:#1d2129;padding:8px 14px;border-radius:4px;text-decoration:none;font-size:14px';
const hint=document.createElement('button');hint.textContent='点击进入全屏大屏';hint.className='screen-hint';
document.body.append(back,hint);
const go=async()=>{try{await document.documentElement.requestFullscreen();hint.remove()}catch{}};
hint.onclick=e=>{e.stopPropagation();go()};
document.addEventListener('pointerdown',function once(e){if(e.target!==back&&!document.fullscreenElement)go()},{once:true});
})();
