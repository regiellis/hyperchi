"""Browser smoke checks against a running showcase (default port 9999).
Run from examples/showcase with: python scripts/smoke.py
Requires the Python playwright package and Chromium/Chrome.
Set SHOWCASE_URL and CHROME_PATH to override local defaults.
"""
from playwright.sync_api import sync_playwright, expect
import json
from pathlib import Path
import os
import shutil
BASE=os.environ.get('SHOWCASE_URL', 'http://localhost:9999').rstrip('/')
CHROME=os.environ.get('CHROME_PATH') or shutil.which('google-chrome') or shutil.which('chromium')
Path('tmp/screenshots').mkdir(parents=True, exist_ok=True)
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=CHROME,headless=True,args=['--no-sandbox','--enable-unsafe-swiftshader'])
 context=b.new_context(viewport={'width':1440,'height':1000},color_scheme='dark',permissions=['clipboard-read','clipboard-write'])
 page=context.new_page()
 errors=[]
 page.on('pageerror', lambda e:errors.append(str(e)))
 page.on('console', lambda m:errors.append(m.text) if m.type=='error' else None)
 def visit(path):
  res=page.goto(BASE+path,wait_until='domcontentloaded')
  assert res.status==200, path
  assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), f'Overflow on {path}'
 page.goto(BASE,wait_until='domcontentloaded')
 page.wait_for_timeout(1200)
 expect(page.locator('#sculpture')).to_have_class('sculpture ready')
 canvas=page.locator('#sculpture canvas')
 bounds=canvas.bounding_box()
 assert bounds['x']==0 and bounds['width']==1440
 assert bounds==page.locator('.hero').bounding_box()
 first=canvas.screenshot();page.wait_for_timeout(500)
 assert first!=canvas.screenshot(), 'The accretion disk should animate'
 page.get_by_role('button',name='Pause motion',exact=True).click()
 still=canvas.screenshot();page.wait_for_timeout(500)
 assert still==canvas.screenshot(), 'Pause must freeze the disk'
 page.get_by_role('button',name='Play motion',exact=True).click()
 page.locator('#send-request').click()
 expect(page.locator('#echo-out')).to_contain_text('negotiated:')
 page.get_by_role('button',name='Try JSON').click()
 expect(page.locator('#echo-out')).to_contain_text('"htmx":true')
 expect(page.locator('#proof .metric').last).to_contain_text('live')
 page.get_by_role('button',name='Dither').click()
 expect(page.get_by_role('button',name='Dither')).to_have_attribute('aria-pressed','true')
 page.locator('.flow-stage').scroll_into_view_if_needed()
 expect(page.locator('.flow-stage')).to_have_class('flow-stage ready')
 page.locator('.showcase-reel').scroll_into_view_if_needed()
 expect(page.locator('.showcase-stage')).to_contain_class('loaded')
 page.wait_for_timeout(600)
 # A flat color compresses to a few KB; a drawn screenshot does not.
 assert len(page.locator('.showcase-stage').screenshot())>40000, 'The showcase stage is blank'
 page.locator('.showcase-row',has_text='Dice Arena').hover()
 expect(page.locator('.showcase-row.current')).to_contain_text('Dice Arena')
 visit('/experiments/round-trip')
 page.locator('#send-request').click()
 expect(page.locator('#echo-out')).to_contain_text('negotiated:')
 visit('/experiments/live-metrics')
 expect(page.locator('#proof .metric').last).to_contain_text('live')
 # The room shows only lines sent after its socket opens, which takes longer over a real network.
 page.add_init_script('''window.WebSocket = class extends WebSocket {
  constructor(...args) { super(...args); this.addEventListener('open', () => { window.socketOpen = true }) }
 }''')
 visit('/experiments/room')
 page.wait_for_function('window.socketOpen')
 page.locator('#message').fill('HyperChi browser smoke')
 page.get_by_role('button',name='Send').click()
 expect(page.locator('#activity-log')).to_contain_text('HyperChi browser smoke')
 visit('/experiments/search')
 page.locator('#search').fill('upload')
 expect(page.locator('#search-results')).to_contain_text('pload')
 expect(page.locator('#changelog-list')).not_to_be_empty()
 visit('/experiments/uploads')
 page.locator('input[type=file]').set_input_files({'name':'example.txt','mimeType':'text/plain','buffer':b'Hello HyperChi'})
 page.get_by_role('button',name='Check the file').click()
 expect(page.locator('#upload-out')).to_contain_text('accepted')
 # An executable renamed to .png is refused by its contents. The 422 is the
 # answer under test, so its console line is dropped.
 page.locator('input[type=file]').set_input_files({'name':'photo.png','mimeType':'image/png','buffer':b'\x7fELF\x02\x01\x01'+b'\0'*200})
 page.get_by_role('button',name='Check the file').click()
 expect(page.locator('#upload-out')).to_contain_text('refused')
 print('Renamed executable:',page.locator('#upload-out').inner_text())
 errors[:]=[e for e in errors if '422' not in e]
 visit('/experiments/steps')
 page.locator('input[name=email]').fill('demo@example.com')
 page.locator('#wizard button[type=submit]').click()
 expect(page.locator('select[name=role]')).to_be_visible()
 page.locator('select[name=role]').select_option('backend')
 page.locator('#wizard button[type=submit]').click()
 expect(page.locator('#wizard')).to_contain_text('Confirm')
 visit('/experiments/lens')
 expect(page.locator('.lens-stage')).to_contain_class('ready')
 before=page.locator('.lens-stage canvas').screenshot()
 page.get_by_text('Halftone',exact=True).click()
 expect(page.locator('#lens-panel')).to_contain_text('"filter":"halftone"')
 page.wait_for_url('**filter=halftone**')
 assert before!=page.locator('.lens-stage canvas').screenshot(), 'The filter must change the picture'
 for index in ['/experiments','/tools','/showcase']:
  visit(index)
  expect(page.locator('.page-head .sculpture')).to_contain_class('ready')
  links=page.locator(f'main a[href^="{index}/"]').evaluate_all('(as)=>[...new Set(as.map((a)=>a.getAttribute("href")))]')
  assert links, f'{index} lists nothing'
  for link in links:
   assert page.request.get(BASE+link).status==200, link
 visit('/tools/studio')
 visit('/showcase/dice-arena')
 page.goto(BASE,wait_until='domcontentloaded')
 page.locator('.install-command button').click()
 expect(page.locator('.install-command button')).to_have_text('Copied')
 assert page.evaluate('navigator.clipboard.readText()')=='go get github.com/regiellis/hyperchi'
 page.locator('.theme-control').click()
 assert page.evaluate('document.documentElement.dataset.theme')=='light'
 page.screenshot(path='tmp/screenshots/home-light.png',full_page=True)
 for path,title in [('/docs','Getting started'),('/docs/routing','Routing & responses'),('/docs/templates','Templates'),('/docs/realtime','Realtime'),('/docs/directives','Directives')]:
  res=page.goto(BASE+path,wait_until='domcontentloaded')
  assert res.status==200
  expect(page.locator('h1')).to_have_text(title)
  expect(page.locator('.docs-sidebar a[aria-current]')).to_have_count(1)
  assert page.locator('canvas').count()==0
  assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
 page.get_by_role('button',name='Add one').click()
 expect(page.locator('output')).to_have_text('1')
 page.get_by_role('button',name='Reset',exact=True).click()
 expect(page.locator('output')).to_have_text('0')
 page.locator('#docs-search').fill('xyz-no-topic')
 expect(page.locator('.docs-empty')).to_be_visible()
 page.locator('#docs-search').fill('routing')
 expect(page.locator('.docs-sidebar nav a:visible')).to_have_count(1)
 page.locator('#docs-search').fill('')
 page.screenshot(path='tmp/screenshots/docs-light.png',full_page=True)
 page.locator('.theme-control').click()
 page.wait_for_timeout(300)
 page.screenshot(path='tmp/screenshots/docs-dark.png',full_page=True)
 for width in [390,768,1024,2560]:
  page.set_viewport_size({'width':width,'height':844})
  page.goto(BASE,wait_until='domcontentloaded')
  page.wait_for_timeout(900)
  assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), f'Overflow at {width}'
  bounds=page.locator('#sculpture').bounding_box()
  assert bounds['x']==0 and bounds['width']==width
  assert bounds==page.locator('.hero').bounding_box()
  if width>767:
   expect(page.locator('#sculpture')).to_have_class('sculpture ready')
   assert page.locator('#sculpture canvas').bounding_box()==bounds
  page.screenshot(path=f'tmp/screenshots/home-{width}.png',full_page=True)
  if width==390:
   assert page.locator('canvas').count()==0
   page.get_by_role('button',name='Play motion',exact=True).click()
   expect(page.locator('.sculpture')).to_have_class('sculpture ready')
   page.get_by_role('button',name='Pause motion',exact=True).click()
   page.get_by_role('button',name='Menu',exact=True).click()
   expect(page.locator('#mobile-nav')).to_be_visible()
   page.locator('#mobile-nav').get_by_role('link',name='Documentation').click()
   expect(page.locator('h1')).to_have_text('Getting started')
   assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
   page.screenshot(path='tmp/screenshots/docs-mobile.png',full_page=True)
 reduced=b.new_context(viewport={'width':1280,'height':900},reduced_motion='reduce',color_scheme='dark')
 rp=reduced.new_page();rp.goto(BASE,wait_until='domcontentloaded');rp.wait_for_timeout(900)
 expect(rp.locator('.motion-control')).to_have_text('Play motion')
 assert rp.locator('canvas').count()==0
 assert rp.locator('.sculpture-poster').evaluate('(el)=>el.naturalWidth === el.naturalHeight && el.naturalWidth > 0')
 assert rp.locator('h1').is_visible()
 nojs=b.new_context(java_script_enabled=False,viewport={'width':390,'height':844})
 np=nojs.new_page();np.goto(BASE,wait_until='load')
 assert np.locator('h1').is_visible()
 assert np.locator('.sculpture-poster').evaluate('(el)=>el.complete && el.naturalWidth > 0 && el.naturalWidth * 5 === el.naturalHeight * 2')
 print('Browser errors:',errors)
 assert not errors
 print('PASS: routes, filters, experiments, tools, showcase, htmx HTML/JSON, SSE, WebSocket, search, upload, wizard, clipboard, docs filter, directives, themes, responsive layout, reduced motion, no-JS artwork')
 b.close()
