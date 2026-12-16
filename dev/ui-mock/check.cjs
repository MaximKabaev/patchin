// Run from the repository root with Playwright, sharp and Chromium installed.
const { chromium } = require('playwright'),
  fs = require('fs'),
  sharp = require('sharp'),
  http = require('http')
const root = 'dist/screens/'
fs.mkdirSync(root, { recursive: true })
const code = 'K7QX4M',
  operator = 'Alex',
  file = { available: true, size: 9100000, signed: false }
const base = {
  code,
  operator,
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
let current,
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
    for (const width of [1152, 375])
      for (const colorScheme of ['light', 'dark']) {
        const page = await browser.newPage({
          viewport: { width, height: 900 },
          colorScheme,
          userAgent: width === 375 ? 'iPhone Mobile' : 'Macintosh',
        })
        page.on('pageerror', (e) => errors.push(String(e)))
        page.on('console', (e) => {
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
            endReason: 'you stopped it',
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
          if (name === 'start') {
            await page.fill('#code', '234567')
            await page.selectOption('#duration', '30')
            await page.check('#ask')
            stream.write('data: ' + JSON.stringify({ ...current, operator }) + '\n\n')
            await page.getByText(operator, { exact: true }).waitFor()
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
            fs.writeFileSync(root + name + '-' + width + '.png', shot)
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
          if (name === 'start') await page.click('button')
          if (name === 'approval') await page.click('article .primary')
          if (name === 'empty') {
            await page.click('#ask')
            await page.click('.stop')
          }
        }
        await sharp({
          create: { width: 950, height: 696, channels: 3, background: '#888' },
        })
          .composite(montage)
          .png()
          .toFile('/tmp/patchtest/' + width + colorScheme + '.png')
        await page.close()
      }
    console.log(errors, posts.slice(0, 4))
    if (errors.length || posts.length !== 16) process.exitCode = 1
  } finally {
    await browser.close()
    server.close()
  }
})
