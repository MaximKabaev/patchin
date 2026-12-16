const panel = document.querySelector('#panel')
const page = document.body.dataset.page
const code = location.pathname.slice(1).toUpperCase()
const hero = '<img class="hero" src="/assets/friend.svg" alt="">'
const warning =
  '<p class="note"><svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M12 2 3 6v5q0 7 9 11 9-4 9-11V6Z"/><path d="m8 11 3 3 5-5"/></svg><span><strong>Only continue if you asked someone you know for help.</strong> If this came out of the blue, close this page.</span></p>'
function show(title, description, body = '') {
  document.title = title + ' · PatchIn'
  panel.innerHTML =
    hero + '<h1>' + title + '</h1><p>' + description + '</p>' + body
}
function notice(title, description) {
  show(
    title,
    description,
    '<a class="button primary" href="/">Enter another code</a>',
  )
}
function home() {
  show(
    'Get help with your computer',
    'PatchIn lets you give someone you trust temporary access to your computer. You can watch each step and stop at any time.',
    '<form><label for="code">Your six-character code</label><input id="code" type="text" placeholder="K7QX4M" autocomplete="off" spellcheck="false" required><button class="primary">Continue →</button></form>' +
      warning,
  )
  const input = document.querySelector('input')
  input.oninput = () => input.setCustomValidity('')
  input.form.onsubmit = (e) => {
    e.preventDefault()
    const value = input.value.trim().toUpperCase()
    if (/^[23456789ABCDEFGHJKMNPQRSTVWXYZ]{6}$/.test(value))
      location.assign('/' + value)
    else {
      input.setCustomValidity('Check the six letters and numbers in your code.')
      input.reportValidity()
    }
  }
}
function mobile() {
  show(
    'Open this link on your computer',
    'Send this link to the Mac or Windows PC that needs help. PatchIn runs there.',
    '<input aria-label="Invitation link" type="text" readonly><button class="primary">Copy link</button>' +
      warning,
  )
  const input = panel.querySelector('input')
  input.value = location.origin + '/' + code
  const copy = panel.querySelector('button')
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(input.value)
      copy.textContent = 'Link copied'
    } catch {
      input.select()
      copy.textContent = 'Select Copy on your device'
    }
  }
  if (navigator.share) {
    const share = document.createElement('button')
    share.textContent = 'Share link'
    share.onclick = () => navigator.share({ url: input.value }).catch(() => {})
    copy.after(share)
  }
}
function download(os, data) {
  const mac = os === 'mac'
  const name = mac ? 'Mac' : 'Windows'
  const file = data.downloads[os]
  if (!file.available)
    return (
      '<p>PatchIn for ' +
      name +
      ' is unavailable. Ask your helper for another option.</p>'
    )
  const steps = mac
    ? 'Open the ZIP file if Safari hasn’t already opened it. Then open <strong>PatchIn ' +
      code +
      '</strong>.'
    : 'Open <strong>PatchIn-' + code + '.exe</strong> in your downloads.'
  const unsigned = mac
    ? 'On macOS 15 or later, if opening is blocked, go to <strong>System Settings → Privacy &amp; Security → Open Anyway</strong>.'
    : 'If you see “Windows protected your PC”, choose <strong>More info → Run anyway</strong>.'
  return (
    '<a class="button primary" href="/dl/' +
    code +
    '/' +
    os +
    '" download>↓ Download for ' +
    name +
    '</a><small>' +
    (file.size / 1e6).toFixed(1) +
    ' MB · ' +
    (mac ? 'ZIP' : 'EXE') +
    '</small><ol><li>' +
    steps +
    ' Keep the original name.</li>' +
    (file.signed
      ? ''
      : '<li>This app is unsigned. Only proceed if you trust the sender. ' +
        unsigned +
        '</li>') +
    '<li>Choose a duration, then click <strong>Give access</strong>. The button shows how long access will last.</li></ol>'
  )
}
async function invite() {
  try {
    const response = await fetch('/api/link/' + code)
    if (response.status === 429)
      return notice(
        'Too many attempts',
        'Wait a few minutes before trying again.',
      )
    if (!response.ok) throw Error()
    const data = await response.json()
    if (data.state === 'used')
      return notice(
        'Already in use',
        'This link is active on a computer. Ask for a new link if you need one.',
      )
    if (data.state === 'ended')
      return notice(
        'Session ended',
        'Access is over. Ask your helper for a new link to start again.',
      )
    if (data.state !== 'ready')
      return notice(
        'Link unavailable',
        'This link may have expired. Check the code or ask for a new link.',
      )
    const ua = navigator.userAgent
    if (
      /Android|iPhone|iPad|Mobile/i.test(ua) ||
      (navigator.maxTouchPoints > 1 && /Macintosh/.test(ua)) ||
      !/Macintosh|Windows/i.test(ua)
    )
      return mobile()
    const mac = /Macintosh/.test(ua)
    show(
      'Get help from <span></span>',
      'Download PatchIn to get help remotely. You choose how long access lasts. Downloading the app doesn’t give anyone access.',
      warning +
        download(mac ? 'mac' : 'windows', data) +
        '<details><summary>Using ' +
        (mac ? 'Windows' : 'a Mac') +
        '?</summary>' +
        download(mac ? 'windows' : 'mac', data) +
        '</details>',
    )
    panel.querySelector('h1 span').textContent = data.operator || 'your helper'
    document.title = 'Download PatchIn'
  } catch {
    show(
      'Couldn’t check your link',
      'Check your internet connection and try again.',
      '<button class="primary">Try again</button>',
    )
    panel.querySelector('button').onclick = invite
  }
}
if (page === 'index') home()
else if (page === '404')
  notice(
    'Page not found',
    'Check the link or enter the code your helper sent you.',
  )
else invite()
