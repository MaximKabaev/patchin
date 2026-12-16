// Run from the repository root with Playwright, sharp and Chromium installed.
const { chromium } = require('playwright'),
  fs = require('fs'),
  sharp = require('sharp'),
  http = require('http')
const assert = require('node:assert/strict')
const temp = fs.mkdtempSync(require('os').tmpdir() + '/patchin-ui-')
const root = 'dist/screens/'
fs.mkdirSync(root, { recursive: true })
const code = 'K7QX4M',
  operator = 'Alex',
  file = { available: true, size: 9100000, signed: false }
const base = {
  code,
  operator,
  operatorRu: 'Алекс',
  computer: 'Anna’s MacBook',
  os: 'macOS 15.2',
  until: new Date(Date.now() + 3600000),
  askEach: false,
  downloads: { mac: file, windows: file },
}
const items = Array.from({ length: 36 }, (_, id) => ({
  id: String(id),
  kind: ['exec', 'get', 'put'][id % 3],
  why: [
    'Check the network settings',
    'Read the diagnostic log',
    'Save the updated settings',
  ][id % 3],
  cmd: 'ifconfig -a',
  path: '/Users/anna/Documents/diagnostics.txt',
  size: 9000,
  state: id === 0 ? 'running' : 'done',
  status: [
    'ok',
    'error',
    'rolled_back',
    'cancelled',
    'denied',
    'timeout',
    'ok',
  ][id % 7],
  exit: id === 6 ? 1 : 0,
  time: new Date(),
})).reverse()
const ask = {
  ...items.at(-1),
  id: 'pending',
  state: 'asking',
  admin: true,
  cmd:
    'echo "<script>test</script>"\n' +
    'echo checking\n'.repeat(22) +
    'x'.repeat(500),
}
let rejection,
  current,
  stream,
  posts = []
const server = http.createServer((req, res) => {
  res.setHeader(
    'Content-Security-Policy',
    "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
  )
  const path = req.url.split('?')[0]
  if (path === '/api/events') {
    res.setHeader('Content-Type', 'text/event-stream')
    stream = res
    return res.write('data: ' + JSON.stringify(current) + '\n\n')
  }
  if (req.method === 'POST') {
    let body = ''
    req.on('data', (v) => (body += v))
    return req.on('end', () => {
      if (rejection) {
        res.writeHead(400, { 'Content-Type': 'application/json' })
        return res.end(JSON.stringify({ error: rejection }))
      }
      posts.push([path, req.headers['x-patchin-token'], JSON.parse(body)])
      res.writeHead(204)
      res.end()
    })
  }
  if (path.startsWith('/api/')) return res.end(JSON.stringify(current))
  const asset = /^\/assets\/[a-z]+\.(css|js|svg)$/.test(path)
  const name = asset
    ? path
    : '/' +
      (current.phase
        ? 'index'
        : path === '/'
          ? 'index'
          : path === '/bad'
            ? '404'
            : 'link') +
      '.html'
  res.setHeader(
    'Content-Type',
    {
      js: 'text/javascript',
      css: 'text/css',
      svg: 'image/svg+xml',
      html: 'text/html',
    }[name.split('.').pop()] + '; charset=utf-8',
  )
  res.end(
    fs.readFileSync(
      'internal/' + (current.phase ? 'helper/ui' : 'relay/web') + name,
    ),
  )
})
server.listen(0, '127.0.0.1', async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROME,
    args: ['--no-sandbox'],
  })
  try {
    const url = 'http://127.0.0.1:' + server.address().port
    const errors = []
    for (const locale of ['en-US', 'ru-RU'])
      for (const width of [1152, 375])
        for (const colorScheme of ['light', 'dark']) {
          const ru = locale === 'ru-RU'
          const lang = locale.slice(0, 2)
          const page = await browser.newPage({
            locale,
            viewport: { width, height: 900 },
            colorScheme,
            userAgent: width === 375 ? 'iPhone Mobile' : 'Macintosh',
          })
          page.on('pageerror', (e) => errors.push(String(e)))
          page.on('console', (e) => {
            // Chromium logs a network diagnostic for deliberate HTTP 400 responses.
            if (
              e.location().url === url + '/api/allow' &&
              e.text().includes('400 (Bad Request)')
            )
              return
            if (e.type() === 'error') errors.push(e.text())
          })
          const montage = []
          for (const name of [
            'home',
            'ready',
            'used',
            'missing',
            'ended',
            '404',
            'start',
            'connecting',
            'empty',
            'connected',
            'approval',
            'reconnecting',
            'over',
          ]) {
            const app = [
              'start',
              'connecting',
              'empty',
              'connected',
              'approval',
              'reconnecting',
              'over',
            ].includes(name)
            current = {
              ...base,
              operator: name === 'start' ? '' : operator,
              operatorRu: name === 'start' ? '' : base.operatorRu,
              state: name,
              phase: app
                ? { empty: 'connected', approval: 'connected', over: 'ended' }[
                    name
                  ] || name
                : '',
              items:
                name === 'approval'
                  ? [...items, ask]
                  : ['connected', 'reconnecting'].includes(name)
                    ? items
                    : [],
              endReason: 'stopped',
              error: '',
            }
            if (ru)
              current.items = current.items.map((i) => ({
                ...i,
                why: {
                  exec: 'Проверить настройки сети',
                  get: 'Прочитать журнал диагностики',
                  put: 'Сохранить новые настройки',
                }[i.kind],
              }))
            if (name === 'home') {
              await page.addInitScript(
                (locale) =>
                  Object.defineProperty(navigator, 'languages', {
                    value: ['fr-FR', locale, 'ru', 'en'],
                  }),
                locale,
              )
            }
            await page.goto(
              url +
                (app
                  ? '/?t=test'
                  : name === 'home'
                    ? '/'
                    : name === '404'
                      ? '/bad'
                      : '/' + code),
            )
            await page.waitForSelector('h1')
            assert.equal(await page.locator('html').getAttribute('lang'), lang)
            if (name === 'home') {
              await page.fill('#code', 'abc')
              await page.click('#language')
              assert.equal(await page.inputValue('#code'), 'abc')
              await page.reload()
              assert.equal(
                await page.locator('html').getAttribute('lang'),
                ru ? 'en' : 'ru',
              )
              await page.click('#language')
              await page.fill('#code', '')
              await page.locator('#code').blur()
            }
            if (name === 'start') {
              await page.fill('#code', '234567')
              await page.selectOption('#duration', '30')
              await page.check('#ask')
              stream.write(
                'data: ' +
                  JSON.stringify({
                    ...current,
                    operator,
                    operatorRu: base.operatorRu,
                  }) +
                  '\n\n',
              )
              await page
                .getByText(ru ? base.operatorRu : operator, { exact: true })
                .waitFor()
              await page.click('#language')
              assert.equal(
                await page.textContent('#who'),
                ru ? operator : base.operatorRu,
              )
              await page.click('#language')
              if (
                (await page.inputValue('#code')) !== '234567' ||
                (await page.inputValue('#duration')) !== '30' ||
                !(await page.isChecked('#ask'))
              )
                errors.push('late operator reset the form')
              await page.fill('#code', code)
              await page.selectOption('#duration', '60')
              await page.uncheck('#ask')
              await page.locator('#ask').blur()
            }
            if (
              await page.evaluate(
                () => document.documentElement.scrollWidth > innerWidth,
              )
            )
              errors.push('overflow ' + name)
            const shot = await page.screenshot()
            if (
              (width === 1152 &&
                ['home', 'ready', 'start', 'approval', 'connected'].includes(
                  name,
                ) &&
                colorScheme ===
                  (['approval', 'home'].includes(name) ? 'dark' : 'light')) ||
              (width === 375 && name === 'ready' && colorScheme === 'light')
            )
              fs.writeFileSync(
                root + (ru ? 'ru-' : '') + name + '-' + width + '.png',
                shot,
              )
            montage.push({
              input: await sharp(shot)
                .extract({
                  left: width === 375 ? 0 : 216,
                  top: 0,
                  width: width === 375 ? 375 : 720,
                  height: 900,
                })
                .resize({ height: 230 })
                .png()
                .toBuffer(),
              left: (montage.length % 5) * 190,
              top: Math.floor(montage.length / 5) * 232,
            })
            if (name === 'start') await page.click('form button')
            if (name === 'approval') await page.click('article .primary')
            if (name === 'empty') {
              await page.click('#ask')
              await page.click('.stop')
            }
          }
          await sharp({
            create: {
              width: 950,
              height: 696,
              channels: 3,
              background: '#888',
            },
          })
            .composite(montage)
            .png()
            .toFile(temp + '/' + lang + width + colorScheme + '.png')
          if (width === 375 && colorScheme === 'dark') {
            const seen = new Set()
            current = { ...base, phase: 'start', operatorRu: '' }
            await page.goto(url + '/?t=test')
            await page.waitForSelector('#who')
            assert.equal(await page.textContent('#who'), operator)
            for (const error of [
              'bad_code',
              'link_missing',
              'link_expired',
              'link_ended',
              'link_used',
              'unreachable',
              'already_allowed',
              'not_waiting',
              'bad_request',
              'unknown',
            ]) {
              stream.write(
                'data: ' + JSON.stringify({ ...current, error }) + '\n\n',
              )
              await page.waitForFunction(
                (old) => {
                  const message = document.querySelector('#error').textContent
                  return message && !old.includes(message)
                },
                [...seen],
              )
              const message = await page.textContent('#error')
              assert.equal(/[а-яё]/i.test(message), ru)
              seen.add(message)
              stream.write('data: ' + JSON.stringify(current) + '\n\n')
              await page.waitForFunction(
                () => !document.querySelector('#error').textContent,
              )
              rejection = error
              await page.click('form button')
              await page.waitForFunction(
                (expected) =>
                  document.querySelector('#error').textContent === expected,
                message,
              )
              rejection = null
            }
            for (const endReason of [
              'stopped',
              'time_up',
              'operator',
              'page_closed',
              'closed',
              'unknown',
            ]) {
              current = { ...base, phase: 'ended', endReason }
              await page.goto(url + '/?t=test')
              await page.waitForSelector('#reason', { state: 'attached' })
              const reason = await page.textContent('#reason')
              assert.equal(Boolean(reason), endReason !== 'unknown')
              if (reason) assert.equal(/[а-яё]/i.test(reason), ru)
              await page.click('#language')
              assert.equal(
                (await page.textContent('#reason')) === reason,
                endReason === 'unknown',
              )
              await page.click('#language')
            }
          }
          if (width === 1152 && colorScheme === 'dark') {
            await page.addInitScript(() =>
              Object.defineProperty(window, 'localStorage', {
                get() {
                  throw Error('Storage blocked')
                },
              }),
            )
            current = { ...base, state: 'ready' }
            await page.goto(url + '/' + code)
            await page.waitForSelector('h1 span')
            await page.click('summary')
            assert.ok(
              (await page.textContent('details')).includes(
                ru ? 'Выполнить в любом случае' : 'Run anyway',
              ),
            )
            await page.click('#language')
            assert.equal(
              await page.textContent('h1 span'),
              ru ? operator : base.operatorRu,
            )
            assert.ok(
              await page.locator('details').evaluate((node) => node.open),
            )
            current = { ...base, phase: 'start' }
            await page.goto(url + '/?t=test')
            await page.waitForSelector('#who')
            assert.equal(
              await page.textContent('#who'),
              ru ? base.operatorRu : operator,
            )
            await page.click('#language')
            assert.equal(
              await page.textContent('#who'),
              ru ? operator : base.operatorRu,
            )
          }
          await page.close()
        }
    console.log(temp, errors, posts.length)
    assert.deepEqual(
      posts
        .filter(([path]) => path === '/api/allow')
        .map(([, token, body]) => [token, body]),
      Array.from({ length: 8 }, (_, i) => [
        'test',
        { code, minutes: 60, askEach: false, lang: i < 4 ? 'en' : 'ru' },
      ]),
    )
    if (errors.length || posts.length !== 32) process.exitCode = 1
  } finally {
    await browser.close()
    server.close()
  }
})
