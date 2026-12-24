'use strict';
const byId=id=>document.getElementById(id);
const modal=byId('modal'), fields=byId('fields'), submit=byId('submit');
const esc=s=>String(s).replace(/[&<>"']/g,c=>'&#'+c.charCodeAt(0)+';');
let auth='', boards=[], active, operation, selected;
function notice(message=''){
  byId('notice').hidden=!message;
  byId('notice').textContent=message;
}
async function request(path='',body){
  const res=await fetch('/v1/panel'+path,{
    method:body?'POST':'GET',headers:{Authorization:'GitLab '+auth,'Content-Type':'application/json'},
    body:body?JSON.stringify(body):undefined,redirect:'error'
  });
  if(!res.ok)throw Error(({400:'Проверьте адрес репозитория и введённые данные.',403:'Нет доступа. Проверьте токен, права в GitLab и карточку сотрудника.',409:'Данные изменились или совпали несколько карточек. Сверьте их и обновите панель.'})[res.status]||'Сервер недоступен. Проверьте состояние перед повтором.');
  return res.json();
}
function render(){
  const tabs=byId('tabs'),content=byId('content');
  if(!boards.some(b=>b.id===active))active=boards[0]?.id;
  tabs.innerHTML=boards.map(b=>'<button data-tab="'+b.id+'" '+(b.id===active?'aria-current="page"':'')+'>'+esc(b.name)+'</button>').join('');
  const b=boards.find(b=>b.id===active);
  document.querySelector('[data-op=instances]').hidden=!!b&&!boards.some(b=>b.manage);
  if(!b){content.innerHTML='<section class="box"><h2>Пока нет доступных инстансов</h2>Ментейнер может подключить проект GitLab или открыть вам доступ к его состоянию.</section>';return}
  const name=id=>esc(boards.find(t=>t.id===id)?.name||'Инстанс № '+id);
  const messages=(b.messages||[]).map(m=>{
    const time=new Date(m.read||m.delivered||m.sent).toLocaleString('ru-RU');
    const type=m.parent?'Комментарий к № '+m.parent:m['reply-to']?'Результат по № '+m['reply-to']:'Сообщение';
    return '<div class="row"><div><b>'+type+' · № '+m.id+'</b><small>'+name(m.from)+' → '+name(m.to)+'</small></div><small>'+esc(time)+'</small><span class="state '+(m.read?'seen':'')+'">'+(m.read?'Прочитано':m.delivered?'Доставлено':'Отправлено')+'</span></div>';
  }).join('');
  let html='<section class="box"><h2>Сообщения</h2><p>Командный инстанс · '+esc(b.name)+' · №&nbsp;'+b.id+'. Здесь видны только состояния доставки.</p>'+(messages||'Сообщений пока нет.')+'</section>';
  if(b.manage){
    const members=new Map();
    for(const a of b.people||[]){
      if(!members.has(a.account))members.set(a.account,{...a,devices:[]});
      if(a.device)members.get(a.account).devices.push(a.device);
    }
    const people=[...members.values()].map(a=>{
      const devices=a.devices.map(id=>'<div class="bar device"><span>Устройство №&nbsp;'+id+'</span><button data-op="revoke" data-device="'+id+'">Отключить устройство</button></div>').join('');
      return '<div class="member"><div class="bar"><div><b>'+esc(a.card)+'</b><small>GitLab №&nbsp;'+a.account+'</small></div><button data-op="panel" data-account="'+a.account+'" data-enable="'+!a.panel+'">'+(a.panel?'Отозвать доступ к статусам':'Дать доступ к статусам')+'</button></div>'+(devices||'<small>Нет подключённых устройств</small>')+'</div>';
    }).join('');
    const routes=boards.filter(t=>t.id!==active&&t.manage).map(t=>{
      const on=(b.routes||[]).includes(t.id);
      return '<div class="row"><div><b>'+name(active)+' → '+name(t.id)+'</b><small>'+(on?'Отправка разрешена':'Отправка запрещена')+'</small></div><button data-op="route" data-to="'+t.id+'" data-enable="'+!on+'">'+(on?'Запретить':'Разрешить')+'</button></div>';
    }).join('');
    html+='<section class="box"><h2>Сотрудники и устройства</h2><div class="bar actions"><button data-op="invite" class="primary">Пригласить устройство</button><button data-op="panel" data-enable="true">Дать доступ к панели</button></div>'+people+'</section><section class="box"><h2>Направления обмена</h2>'+(routes||'Подключите второй инстанс, которым вы управляете.')+'</section>';
  }
  content.innerHTML=html;
}
async function refresh(message){
  const data=await request();
  boards=data;byId('dashboard').hidden=false;byId('login').hidden=true;byId('logout').hidden=false;
  render();notice(message);
}
byId('login').onsubmit=async e=>{
  e.preventDefault();auth=e.target.elements.token.value.trim();e.target.reset();
  try{await refresh()}catch(e){auth='';notice(e.message)}
};
byId('logout').onclick=()=>location.reload();
byId('refresh').onclick=()=>refresh('Данные обновлены.').catch(e=>{boards=[];render();notice(e.message)});
byId('close').onclick=()=>modal.close();
modal.onclose=()=>{fields.replaceChildren();byId('problem').textContent=''};
document.onclick=e=>{
  const d=e.target.dataset;if(!d)return;
  if(d.tab){active=Number(d.tab);render();notice();return}
  if(!d.op)return;
  operation=d.op;selected={instance:active,enable:d.enable==='true'};
  for(const key of ['account','device','to'])if(d[key])selected[key]=Number(d[key]);
  byId('title').textContent=e.target.textContent;
  submit.hidden=false;submit.disabled=false;submit.textContent='Подтвердить';
  fields.innerHTML=operation==='instances'?'<label>Ссылка на проект GitLab<input type="url" required name="url" placeholder="https://git.example.org/group/team"></label>':
    (operation==='invite'||operation==='panel')&&!d.account?'<label>Числовой ID сотрудника в GitLab<input type="number" min="1" required name="account"></label><p>В карточке сотрудника должен быть указан логин GitLab.</p>':
    operation==='revoke'?'Устройство № '+d.device+' потеряет доступ. Другие устройства продолжат работать.':
    operation==='panel'?'Сотрудник № '+d.account+'. Изменение касается всех устройств. Права ментейнера сохранятся.':
    'Направление № '+active+' → № '+d.to+'. Обратное направление не изменится.';
  modal.showModal();
};
byId('action').onsubmit=async e=>{
  e.preventDefault();submit.disabled=true;byId('problem').textContent='';
  const form=new FormData(e.target);
  if(form.has('url'))selected.url=form.get('url').trim();
  if(form.has('account'))selected.account=Number(form.get('account'));
  try{
    const result=await request('/'+operation,selected);
    if(operation==='instances')active=result.id;
    if(operation==='invite'){
      submit.hidden=true;byId('title').textContent='Одноразовая ссылка';
      fields.innerHTML='<p>Передайте лично сотруднику. Срок действия — 15 минут.</p><input aria-label="Ссылка на подключение" readonly><button type="button">Скопировать</button>';
      const link=fields.querySelector('input');link.value=location.origin+'/#'+result;
      fields.querySelector('button').onclick=async ev=>{link.select();try{await navigator.clipboard.writeText(link.value);ev.target.textContent='Скопировано'}catch{byId('problem').textContent='Скопируйте выделенную ссылку вручную.'}};
    }else modal.close();
    await refresh('Изменения сохранены.');
  }catch(err){if(modal.open)byId('problem').textContent=err.message;else notice(err.message)}
  finally{submit.disabled=false}
};
if(location.hash){history.replaceState(null,'','/');notice('Введите ссылку в командной строке на устройстве. В браузере приглашение не расходуется.')}
