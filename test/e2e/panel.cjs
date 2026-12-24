const {chromium}=require('playwright-core');
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH,args:['--disable-dev-shm-usage']});
 try{
 for (const width of [1440,390])for(const colorScheme of ['light','dark']){
 const p=await browser.newPage({viewport:{width,height:width===390?844:1000},colorScheme});
 const errors=[];
 p.on('pageerror',err=>errors.push(String(err)));
 p.on('console',msg=>{if(msg.type()==='error')errors.push(msg.text())});
 p.setDefaultTimeout(4000);
 const snap=async name=>{if(await p.evaluate(()=>document.documentElement.scrollWidth>innerWidth))throw Error('overflow');if(process.env.VAIBE_SCREENSHOTS && name!=='invite') await p.screenshot({path:process.env.VAIBE_SCREENSHOTS+'/'+name+width+colorScheme+'.png',fullPage:true})};
 const click=async name=>p.getByRole('button',{name,exact:true}).first().click();
 await p.goto(process.argv[2]);await snap('login');
 await p.locator('[name=token]').fill('owner');await click('Войти');await click('Разработка');
 await snap('panel');
 for(const name of ['Добавить инстанс','Дать доступ к панели','Отключить устройство','Отозвать доступ к статусам','Запретить','Пригласить устройство']){
 await click(name);await snap(name); if(name==='Пригласить устройство'){await p.locator('[name=account]').fill('2');await click('Подтвердить');await p.locator('[readonly]').waitFor();await snap('invite')}await click('Закрыть');
 }
 await click('Выйти');await p.locator('[name=token]').fill('observer');await click('Войти');
 await p.getByText('Сообщения',{exact:true}).waitFor();await snap('observer');
 if(await p.getByText('Пригласить устройство').count())throw Error('wrong permissions');
 if(errors.length)throw Error(errors.join(', '));
 console.log(width,colorScheme,'ok');await p.close();
 }
 }finally{await browser.close()}
})().catch(err=>{console.error(err);process.exitCode=1})
