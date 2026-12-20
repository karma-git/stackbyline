import{C as e,E as t,O as n,S as r,_ as i,b as a,h as o,o as s,t as c,v as l,x as u,y as d}from"./index-ag3v1f3k.js";import{guides as f,maintainer as p,md as m,t as h}from"./showcase-DBDsIy32.js";var g={name:`circle-check`,size:24,node:[[`circle`,{cx:`12`,cy:`12`,r:`10`,key:`1mglay`}],[`path`,{d:`m16 9-5.5 5.5L8 12`,key:`xofnsj`}]],aliases:[`check-circle-2`]};g.node;var _=d(g),v={name:`circle-pause`,size:24,node:[[`circle`,{cx:`12`,cy:`12`,r:`10`,key:`1mglay`}],[`line`,{x1:`10`,x2:`10`,y1:`15`,y2:`9`,key:`c1nkhi`}],[`line`,{x1:`14`,x2:`14`,y1:`15`,y2:`9`,key:`h65svq`}]],aliases:[`pause-circle`]};v.node;var y=d(v),b=n(t(),1),x=`---
title: "When to release empty Karpenter nodes"
description: "A test plan for reducing the delay from ten minutes to five in one service pool."
tags: [kubernetes, karpenter]
related:
  - repository: company/infrastructure
    path: kubernetes/karpenter/nodepool.yaml
    symbol: consolidateAfter
---
In this pool, Karpenter waits ten minutes before starting consolidation on an empty node.

\`\`\`yaml
disruption:
  consolidationPolicy: WhenEmpty
  consolidateAfter: 10m
\`\`\`

## What to measure on one service

- How often does demand return between minutes five and ten?
- How long does it take to get from a pending pod to the first successful request?
- What happens to the cost per completed job?

## When to roll back

Write down the condition that would make your team restore the previous delay.
`,S=`---
title: "Когда освобождать пустые узлы Karpenter"
description: "План проверки для сервисного пула перед изменением интервала с десяти минут до пяти."
tags: [kubernetes, karpenter]
related:
  - repository: company/infrastructure
    path: kubernetes/karpenter/nodepool.yaml
    symbol: consolidateAfter
---
Сейчас Karpenter ждёт десять минут, прежде чем начать консолидацию пустого узла в этом пуле.

\`\`\`yaml
disruption:
  consolidationPolicy: WhenEmpty
  consolidateAfter: 10m
\`\`\`

## Что проверим на одном сервисе

- Как часто нагрузка возвращается между пятой и десятой минутами?
- Сколько времени проходит от появления ожидающего пода до первого успешного запроса?
- Как меняется стоимость выполнения одной задачи?

## Когда откатим изменение

Запишите здесь условие, при котором команда вернёт прежний интервал.
`,C=a();function w({ru:e}){let[t,n]=b.useState(!1);return C.jsxs(`figure`,{className:`story-example`,children:[C.jsxs(`figcaption`,{className:`example-head`,children:[e?`Публикация из Git`:`Git publishing model`,C.jsxs(`label`,{children:[C.jsx(`input`,{type:`checkbox`,checked:t,onChange:e=>n(e.target.checked)}),e?`Имитировать сбой`:`Simulate Git outage`]})]}),C.jsx(`dl`,{"aria-live":`polite`,"aria-atomic":`true`,children:[[e?`Чтение и поиск`:`Read and search`,`PostgreSQL → Go`],[e?`Скачать Markdown`:`Download Markdown`,`Git @ SHA → Go`],[e?`Обновление из Git`:`Publish a merge`,`Git → Go → PostgreSQL`]].map(([n,r],i)=>{let a=t&&i>0;return C.jsxs(`div`,{children:[C.jsxs(`dt`,{children:[n,C.jsx(`small`,{children:r})]}),C.jsxs(`dd`,{children:[a?C.jsx(y,{size:17}):C.jsx(_,{size:17}),a?e?`Недоступно`:`Unavailable`:e?`Доступно`:`Available`]})]},n)})})]})}function T({ru:e}){return C.jsxs(`div`,{className:`story-example sample`,children:[C.jsxs(`a`,{className:`btn primary`,download:e?`karpenter-ru.md`:`karpenter-en.md`,href:`data:text/markdown;charset=utf-8,`+encodeURIComponent(e?S:x),children:[C.jsx(o,{size:17}),e?`Скачать пример .md`:`Download sample .md`]}),C.jsxs(u,{to:`/write`,children:[e?`Открыть редактор`:`Open editor`,` `,C.jsx(i,{size:17})]})]})}function E({guide:e}){let{page:t,lang:n,path:r,title:a,description:o,body:d}=e,g=n===`ru`,_=h[n],v=g?{story:`История`,architecture:`Архитектура`,usage:`Как пользоваться`}:{story:`Story`,architecture:`Architecture`,usage:`How to use`};return b.useEffect(()=>{let e=document.title,t=document.documentElement.lang;return document.documentElement.lang=n,document.title=a+` · `+p.name,window.scrollTo(0,0),()=>{document.title=e,document.documentElement.lang=t}},[n,a]),C.jsxs(`div`,{className:`story-page`,lang:n,children:[C.jsxs(`header`,{className:`story-head`,children:[C.jsxs(u,{to:`/`,className:`brand`,children:[C.jsx(s,{}),`Stackbyline`]}),C.jsxs(`div`,{className:`languages`,role:`group`,"aria-label":g?`Выбор языка`:`Language`,children:[C.jsx(u,{to:r,lang:`en`,"aria-current":g?void 0:`page`,children:`English`}),C.jsx(u,{to:r+`/ru`,lang:`ru`,"aria-current":g?`page`:void 0,children:`Русский`})]}),C.jsx(c,{})]}),C.jsxs(`main`,{className:`story`,children:[C.jsx(`nav`,{className:`story-nav`,"aria-label":g?`О проекте`:`About Stackbyline`,children:f.filter(e=>e.lang===n).map(e=>C.jsx(u,{to:e.showcasePath,"aria-current":e.page===t?`page`:void 0,children:v[e.page]},e.page))}),C.jsx(`h1`,{children:a}),C.jsxs(u,{className:`story-author`,to:`/people/`+p.id,children:[C.jsx(`img`,{src:p.avatar,alt:``,width:44,height:44}),C.jsxs(`div`,{children:[C.jsx(`strong`,{children:p.name}),C.jsx(`small`,{children:p.bio})]})]}),C.jsx(`p`,{className:`story-intro`,children:o}),t===`story`?C.jsxs(C.Fragment,{children:[C.jsx(`p`,{children:_.story}),C.jsx(`h2`,{children:_.search}),C.jsx(`blockquote`,{children:_.question}),C.jsx(`p`,{children:_.answer}),C.jsx(`h2`,{children:_.writing}),C.jsx(`p`,{children:_.markdown}),C.jsx(`p`,{children:_.translation}),C.jsx(`h2`,{children:_.choices}),C.jsx(`p`,{children:_.reason}),C.jsx(`p`,{children:_.closing}),C.jsxs(`aside`,{className:`story-next`,children:[C.jsxs(u,{to:g?`/about/architecture/ru`:`/about/architecture`,children:[g?`Как читать статьи во время сбоя GitHub`:`How articles stay online during a GitHub outage`,` `,C.jsx(i,{size:17})]}),C.jsxs(u,{to:g?`/about/usage/ru`:`/about/usage`,children:[g?`Как найти статью из VS Code или Zed`:`Find an article from VS Code or Zed`,` `,C.jsx(i,{size:17})]})]})]}):C.jsxs(C.Fragment,{children:[t===`architecture`?C.jsx(w,{ru:g}):C.jsx(T,{ru:g}),C.jsx(`div`,{className:`prose`,dangerouslySetInnerHTML:{__html:m.render(d)}})]}),C.jsxs(`div`,{className:`story-links`,children:[C.jsxs(u,{to:`/`,children:[C.jsx(l,{size:16}),_.back]}),C.jsxs(u,{to:`/article/running-karpenter-in-production`,className:`btn primary`,children:[_.try,C.jsx(i,{size:16})]})]})]})]})}function D(){let t=e().pathname.replace(/\/$/,``),n=f.find(e=>e.showcasePath===t);return n?C.jsx(E,{guide:n},t):C.jsx(r,{replace:!0,to:`/about`})}export{D as default};