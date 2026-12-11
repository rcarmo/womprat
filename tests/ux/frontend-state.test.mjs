import { test, expect } from 'bun:test';
import { readFileSync } from 'node:fs';

const source = readFileSync(new URL('../../cmd/womprat/frontend/index.html', import.meta.url), 'utf8');
function extract(startMarker, endMarker, returns) {
  const begin = source.indexOf(startMarker);
  const end = source.indexOf(endMarker, begin);
  if (begin < 0 || end < 0) throw new Error(`cannot extract ${startMarker}`);
  return Function(`${source.slice(begin, end)}; return ${returns}`)();
}

const tabHelpers = extract('function tabDropBeforeID(', 'function updateRemoteTabTitle(', '{ tabDropBeforeID, reorderTab }');

function recentHarness() {
  const render = extract('const recentCards = new Map();', 'async function loadRecentTabs()', 'renderRecentTabs');
  class Element {
    children = [];
    attributes = {};
    listeners = {};
    parent = null;
    className = '';
    text = '';
    get textContent() { return this.text; }
    set textContent(value) {
      for (const child of [...this.children]) child.remove();
      this.text = value;
    }
    get firstElementChild() { return this.children[0] || null; }
    get nextElementSibling() { return this.parent?.children[this.parent.children.indexOf(this) + 1] || null; }
    addEventListener(name, callback) { this.listeners[name] = callback; }
    setAttribute(name, value) { this.attributes[name] = value; }
    getAttribute(name) { return this.attributes[name] ?? null; }
    insertBefore(child, next) {
      child.remove();
      this.children.splice(next ? this.children.indexOf(next) : this.children.length, 0, child);
      child.parent = this;
    }
    appendChild(child) { this.insertBefore(child, null); }
    append(...children) { for (const child of children) this.appendChild(child); }
    remove() {
      if (!this.parent) return;
      this.parent.children.splice(this.parent.children.indexOf(this), 1);
      this.parent = null;
    }
    set innerHTML(value) { this.textContent = value; }
  }
  const list = new Element();
  const opened = [];
  globalThis.hiddenRecentKeys = new Set();
  globalThis.recentTabKey = tab => tab.url;
  globalThis.document = {
    getElementById: id => id === 'recent-list' ? list : null,
    createElement: () => new Element(),
  };
  globalThis.refreshURLHistoryDatalist = () => {};
  globalThis.sanitizeFaviconURL = value => value || '';
  globalThis.icon = () => 'icon';
  globalThis.activateRecentTab = tab => opened.push(tab);
  return { render, list, opened };
}

const recentTab = i => ({type:'browser', title:`Recent ${i}`, url:`https://example${i}.test/`});

test('Home shows at most ten recent cards in saved order', () => {
  const {render, list} = recentHarness();
  render(Array.from({length: 12}, (_, i) => recentTab(i)));
  expect(list.children).toHaveLength(10);
  expect(list.children[0].children[0].children[1].textContent).toBe('Recent 0');
  expect(list.children[9].children[0].children[1].textContent).toBe('Recent 9');
  expect(list.children[0].children[1].className).toBe('recent-remove');
});

test('Recent refresh keeps existing cards and actions in place and updates their data', () => {
  const {render, list, opened} = recentHarness();
  const [a, b] = [recentTab(0), recentTab(1)];
  render([a, b]);
  const [first, second] = list.children;
  const [open, remove] = first.children;
  const updated = {...a, title:'Updated title', favicon:'https://example0.test/favicon.ico'};
  render([updated, {...b}]);
  expect(list.children[0]).toBe(first);
  expect(list.children[1]).toBe(second);
  expect(first.children[0]).toBe(open);
  expect(first.children[1]).toBe(remove);
  expect(open.children[1].textContent).toBe('Updated title');
  expect(remove.getAttribute('aria-label')).toBe('Remove Updated title from Recent');
  open.listeners.click();
  expect(opened).toEqual([updated]);
  const img = open.children[0].children[0];
  render([b, updated]);
  expect(list.children[0]).toBe(second);
  expect(list.children[1]).toBe(first);
  expect(open.children[0].children[0]).toBe(img);
  hiddenRecentKeys.add(a.url);
  render([b, updated]);
  expect(list.children).toHaveLength(1);
  expect(list.children[0]).toBe(second);
  render([]);
  expect(list.children).toHaveLength(1);
  expect(list.children[0].textContent).toBe('No recent tabs');
});

test('tab drop before/after and append preserve stable ID order', () => {
  globalThis.state = { tabs: [{id:'a'}, {id:'b'}, {id:'c'}] };
  globalThis.validTabID = id => typeof id === 'string' && /^[a-z]+$/.test(id);
  globalThis.renderTabs = () => {};
  globalThis.saveOpenTabs = () => {};
  globalThis.queueNativeTabMutation = operation => Promise.resolve().then(operation);
  globalThis.window = { womprat_reorderTab() {} };
  expect(tabHelpers.tabDropBeforeID('a', 'b', true)).toBe('c');
  tabHelpers.reorderTab('a', '');
  expect(state.tabs.map(t => t.id)).toEqual(['b','c','a']);
  tabHelpers.reorderTab('a', 'b');
  expect(state.tabs.map(t => t.id)).toEqual(['a','b','c']);
  tabHelpers.reorderTab('bad/id', 'b');
  expect(state.tabs.map(t => t.id)).toEqual(['a','b','c']);
});

test('blank-tab navigation registers native state before navigating', async () => {
  const begin = source.indexOf('window.navigateFromBar = async function()');
  const end = source.indexOf('// openSpecialURLPreview', begin);
  const events = [];
  const input = { value: 'example.com' };
  const active = { id:'blank', type:'browser', url:'about:blank' };
  const fn = Function('window','document','performance','clearNavStatus','activeTabObj','openSpecialURLPreview','isBlankBrowserTab','registerLocalTab','openBrowser','state','fetch','applyNavStatus',`const hideAddressSuggestions=()=>{},saveAddressHistory=()=>{};let lastURLBarNavigation={url:'',at:0};${source.slice(begin,end)}; return window.navigateFromBar`)(
    { womprat_navigate: async url => events.push(`navigate:${url}`) },
    { getElementById: () => input }, { now: () => 1000 }, () => {}, () => active, () => false,
    () => true, async () => events.push('register'), () => events.push('open'), {activeTab:'blank'},
    async () => ({ok:true,json:async()=>({url:'http://example.com'})}), () => events.push('error'));
  await fn();
  expect(events).toEqual(['register','navigate:http://example.com']);
});

test('address resolution cannot navigate a superseded submission or different tab', async () => {
  const begin = source.indexOf('window.navigateFromBar = async function()');
  const end = source.indexOf('// openSpecialURLPreview', begin);
  const requests=[], navigated=[];
  const state={activeTab:'a'}, input={value:'first search'};
  let tick=1000;
  const window={womprat_navigate:async target=>navigated.push(target)};
  const fn=Function('window','state','document','performance','fetch','applyNavStatus','clearNavStatus','activeTabObj','openSpecialURLPreview','isBlankBrowserTab','registerLocalTab','openBrowser',`const hideAddressSuggestions=()=>{},saveAddressHistory=()=>{};let lastURLBarNavigation={url:'',at:0};${source.slice(begin,end)};return window.navigateFromBar`)(
    window,state,{getElementById:()=>input},{now:()=>tick+=200},
    ()=>new Promise(resolve=>requests.push(resolve)),()=>{},()=>{},()=>({id:'a',type:'browser'}),()=>false,()=>false,async()=>{},()=>{});
  const first=fn();input.value='second search';const second=fn();
  requests[1]({ok:true,json:async()=>({url:'https://duckduckgo.com/?q=second'})});await second;
  requests[0]({ok:true,json:async()=>({url:'https://duckduckgo.com/?q=first'})});await first;
  expect(navigated).toEqual(['https://duckduckgo.com/?q=second']);
  input.value='third search';const third=fn();state.activeTab='b';
  requests[2]({ok:true,json:async()=>({url:'https://duckduckgo.com/?q=third'})});await third;
  expect(navigated).toHaveLength(1);
});

test('native tab registrations and mutations preserve call order', async () => {
  const begin = source.indexOf('let nativeTabMutationQueue = Promise.resolve();');
  const end = source.indexOf('function loadURLHistory()', begin);
  const events = [];
  const helpers = Function('window',`${source.slice(begin,end)}; return {registerLocalTab,queueNativeTabMutation}`)(
    { womprat_registerLocalTab: async payload => { const tab=JSON.parse(payload); await Bun.sleep(tab.delay); events.push(`register:${tab.id}`); } });
  const registration=helpers.registerLocalTab({id:'blank',delay:10});
  const close=helpers.queueNativeTabMutation(async()=>events.push('close:blank'),'close failed');
  await Promise.all([registration,close]);
  expect(events).toEqual(['register:blank','close:blank']);
});

test('tab persistence coalesces concurrent saves to newest snapshot', async () => {
  const begin = source.indexOf('let pendingTabSnapshot = null;');
  const end = source.indexOf('// Show/hide home panel', begin);
  const snapshots=[];
  globalThis.state={tabs:[{id:'a'}]};
  globalThis.dedupeRecentTabs=tabs=>tabs.map(t=>({...t}));
  globalThis.fetch=async (_url,options)=>{snapshots.push(JSON.parse(options.body).tabs);await Bun.sleep(5);return {ok:true}};
  const rendered=[];
  globalThis.renderRecentTabs=tabs=>rendered.push(tabs.map(t=>t.id));
  const save = Function(`${source.slice(begin,end)}; return saveOpenTabs`)();
  const first=save();
  state.tabs=[{id:'b'}]; save();
  state.tabs=[{id:'c'}]; save();
  await first;
  expect(snapshots).toEqual([[{id:'a'}],[{id:'c'}]]);
  expect(rendered).toEqual([['c']]);
});

test('terminal registration precedes native activation', () => {
  const start=source.indexOf('window.openTerminal = async function');
  const end=source.indexOf('const existingSession = terminalSessions.get',start);
  const body=source.slice(start,end);
  const register=body.indexOf('await registerLocalTab(tab)');
  const activate=body.indexOf('activateTab(tabId');
  expect(register).toBeGreaterThan(-1);
  expect(activate).toBeGreaterThan(register);
});

test('terminal appearance waits for font loading before refit', async () => {
  const begin=source.indexOf('const DEFAULT_TERMINAL_FONT_SIZE');
  const end=source.indexOf('async function loadTerminalAppearance()',begin);
  const fitCalls=[];
  let finishFontLoad;
  const fontReady=new Promise(resolve=>finishFontLoad=resolve);
  const session={fontSize:0,term:{options:{},clearTextureAtlas:()=>fitCalls.push('atlas')},fit:{fit:()=>fitCalls.push('fit')}};
  const apply=Function('terminalSessions','requestAnimationFrame','document',`${source.slice(begin,end)};return applyTerminalAppearance`)(new Map([['tab',session]]),fn=>fn(),{fonts:{load:()=>fontReady}});
  const first=apply({fontSize:18,terminalFont:'consolas'});
  expect(session.fontSize).toBe(0);
  finishFontLoad();
  await first;
  expect(session.fontSize).toBe(18);
  expect(session.term.options.fontSize).toBe(18);
  expect(session.term.options.fontFamily).toContain('Consolas');
  expect(session.term.options.fontFamily).toContain('FiraCode Nerd Font Mono');
  expect(session.term.options.fontFamily.indexOf('FiraCode')).toBeLessThan(session.term.options.fontFamily.indexOf('NSimSun'));
  expect(fitCalls).toEqual(['atlas','fit']);
  await apply({fontSize:99,terminalFont:'unknown'});
  expect(session.fontSize).toBe(14);
  expect(session.term.options.fontFamily).toContain('FiraCode');
});

test('restored exit-node routing remains visible without a configured name',()=>{
  const begin=source.indexOf('async function updateNetworkIndicator()');
  const end=source.indexOf('applyStaticIcons();',begin);
  const pill={textContent:'',title:'',classList:{add(){},remove(){}}};
  const update=Function('window','document',`${source.slice(begin,end)};return updateNetworkIndicator`)(
    {womprat_getNetworkState:async()=>JSON.stringify({exitActive:true,exitNode:''})},
    {getElementById:()=>pill});
  return update().then(()=>{expect(pill.textContent).toBe('Exit node');expect(pill.title).toContain('restored by Tailscale')});
});

test('late history hydration does not overwrite input submitted while loading', async () => {
  const begin = source.indexOf('let persistedAddressHistory = []');
  const end = source.indexOf('let historySuggestionsEnabled', begin);
  let finishLoad;
  const fetch = async (_url,options) => options ? {ok:true} : await new Promise(resolve=>finishLoad=resolve);
  const helpers=Function('fetch','refreshURLHistoryDatalist',`${source.slice(begin,end)};return {loadPersistedAddressHistory,saveAddressHistory,history:()=>persistedAddressHistory};`)(fetch,()=>{});
  const load=helpers.loadPersistedAddressHistory();
  helpers.saveAddressHistory('new search');
  finishLoad({ok:true,json:async()=>({history:['old search']})});await load;
  expect(helpers.history()).toEqual(['new search','old search']);
});

test('post-auth hydration loads appearance before tabs exactly once', async () => {
  const begin = source.indexOf('let shellHydrated = false;');
  const end = source.indexOf('async function checkAuth()', begin);
  const events = [];
  const hydrate = Function('loadTerminalAppearance','loadRecentTabs','hydrateNativeTabs','loadPersistedAddressHistory',`${source.slice(begin,end)}; return hydrateShellAfterAuth`)(
    async () => events.push('appearance'), async () => events.push('recent'), async () => events.push('tabs'), async () => events.push('history'));
  await Promise.all([hydrate(), hydrate()]);
  expect(events).toEqual(['appearance','history','recent','tabs']);
});

test('native hydration selects restored browser and remote tabs without recreating IDs', async () => {
 const begin=source.indexOf('async function hydrateNativeTabs()');
 const end=source.indexOf('// Save tabs on changes',begin);
 const events=[];
 for(const type of ['browser','vnc','rdp','terminal']){
  const tab={id:'restored-'+type,type,url:'https://example.test/',host:'example.test',port:22};
  const state={tabs:[],activeTab:null};
  const hydrate=Function('window','state','location','validTabID','sanitizeTabForSave','renderTabs','updateHomeVisibility','openTerminal','activateTab',`let startupClosedTabIDs=new Set();${source.slice(begin,end)};return hydrateNativeTabs`)(
   {womprat_getTabs:async()=>JSON.stringify({tabs:[tab],activeTab:tab.id})},state,{search:''},()=>true,t=>t,()=>{},()=>{},
   async(_host,_title,_user,_port,options)=>events.push(['terminal',options.id]),id=>events.push([type,id]));
  await hydrate();
  expect(state.tabs.map(t=>t.id)).toEqual([tab.id]);
  expect(state.activeTab).toBe(tab.id);
 }
 expect(events).toEqual(['browser','vnc','rdp','terminal'].map(t=>[t,'restored-'+t]));
});

test('offline shell restores only after the master-password gate', async () => {
 const begin=source.indexOf('async function checkAuth()');
 const end=source.indexOf('function showUnlock()',begin);
 for(const locked of [false,true]){
  const events=[];
  const check=Function('document','fetch','showUnlock','hydrateShellAfterAuth',`${source.slice(begin,end)};return checkAuth`)(
   {getElementById:()=>({classList:{add(){},remove(){}},textContent:''})},
   async()=>({ok:true,json:async()=>({locked,hasKey:false})}),()=>events.push('unlock'),async()=>events.push('hydrate'));
  await check();
  expect(events).toEqual(locked?['unlock']:['hydrate']);
 }
});

test('late startup tab snapshot cannot erase a newly opened tab or its current URL', async () => {
 const begin=source.indexOf('async function hydrateNativeTabs()');
 const end=source.indexOf('// Save tabs on changes',begin);
 let reply;
 const live={id:'live',type:'browser',url:'https://new.example/'};
 const state={tabs:[],activeTab:null},activated=[];
 const hydrate=Function('window','state','location','validTabID','sanitizeTabForSave','renderTabs','updateHomeVisibility','openTerminal','activateTab',`let startupClosedTabIDs=new Set();${source.slice(begin,end)};return hydrateNativeTabs`)(
  {womprat_getTabs:()=>new Promise(resolve=>reply=resolve)},state,{search:''},()=>true,t=>t,()=>{},()=>{},async()=>{},id=>activated.push(id));
 const pending=hydrate();state.tabs=[live];state.activeTab='live';
 reply(JSON.stringify({tabs:[{id:'saved',type:'browser',url:'https://saved.example/'},{...live,url:'https://stale.example/'}],activeTab:'saved'}));
 await pending;
 expect(state.tabs.map(t=>t.id)).toEqual(['saved','live']);
 expect(state.tabs[1].url).toBe('https://new.example/');
 expect(state.activeTab).toBe('live');expect(activated).toEqual(['live']);
});

test('late startup tab snapshot cannot resurrect a closed tab', async () => {
 const begin=source.indexOf('async function hydrateNativeTabs()');
 const end=source.indexOf('// Save tabs on changes',begin);
 let reply;
 const state={tabs:[],activeTab:null},activated=[];
 const helpers=Function('window','state','location','validTabID','sanitizeTabForSave','renderTabs','updateHomeVisibility','openTerminal','activateTab',`let startupClosedTabIDs=new Set();${source.slice(begin,end)};return {hydrateNativeTabs,close:id=>{startupClosedTabIDs.add(id);state.tabs=state.tabs.filter(t=>t.id!==id)},closed:()=>startupClosedTabIDs}`)(
  {womprat_getTabs:()=>new Promise(resolve=>reply=resolve)},state,{search:''},()=>true,t=>t,()=>{},()=>{},async()=>{},id=>activated.push(id));
 const pending=helpers.hydrateNativeTabs();
 helpers.close('closed');
 reply(JSON.stringify({tabs:[{id:'closed',type:'browser',url:'https://closed.example/'}],activeTab:'closed'}));
 await pending;
 expect(state.tabs).toEqual([]);expect(activated).toEqual([]);expect(helpers.closed()).toBe(null);
 expect(source).toContain('startupClosedTabIDs?.add(id)');
});
