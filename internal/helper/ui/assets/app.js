const token = new URLSearchParams(location.search).get('t') || ''
const main = document.querySelector('main')
const panel = document.querySelector('#panel')
const error = document.querySelector('#error')
const hero = '<img class="hero" src="/assets/friend.svg" alt="">'
const check =
  '<label class="check"><input type="checkbox" id="ask">Ask me before every step</label>'
const activity = document.createElement('div')
activity.id = 'activity'
main.append(activity)
const $ = (id) => document.getElementById(id)
let phase, state, lost
async function post(action, body, control) {
  control.disabled = true
  const target = $('message') || error
  target.textContent = ''
  try {
    const res = await fetch('/api/' + action, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Patchin-Token': token },
      body: JSON.stringify(body),
    })
    if (!res.ok)
      target.textContent = (await res.json()).error || 'Please try again.'
    else return true
  } catch {
    target.textContent = 'Couldn’t reach PatchIn. Please try again.'
  } finally {
    control.disabled = false
  }
  return false
}
function start(s) {
  panel.innerHTML =
    hero +
    '<h1>Give <span id="who"></span> access to this computer?</h1><p id="device"></p><p>This gives your helper the same permissions you have to run commands, read and copy files, and make changes. You can watch every step here and stop access at any time.</p><form><label for="code">Session code</label><input id="code" type="text" required autocomplete="off" spellcheck="false"><div class="row space"><label for="duration">Access ends automatically after</label><select id="duration"><option value="30">30 minutes</option><option value="60" selected>1 hour</option><option value="240">4 hours</option></select></div>' +
    check +
    '<small>Only continue if you know this person and asked them for help.</small><button class="primary">Give access for 1 hour</button></form>'
  $('device').textContent = [s.computer, s.os].filter(Boolean).join(' · ')
  $('code').value = s.code || ''
  $('ask').checked = s.askEach
  const button = panel.querySelector('button')
  $('duration').onchange = (e) =>
    (button.textContent = 'Give access for ' + e.target.selectedOptions[0].text)
  $('code').form.onsubmit = (e) => {
    e.preventDefault()
    const code = $('code').value.trim().toUpperCase()
    if (!/^[23456789ABCDEFGHJKMNPQRSTVWXYZ]{6}$/.test(code)) {
      error.textContent = 'Check the six letters and numbers in your code.'
      $('code').focus()
      return
    }
    post(
      'allow',
      { code, minutes: Number($('duration').value), askEach: $('ask').checked },
      button,
    )
  }
}
function clock(time) {
  return new Date(time).toLocaleTimeString(undefined, {
    hour: 'numeric',
    minute: '2-digit',
  })
}
function live() {
  main.className = 'live'
  panel.innerHTML =
    '<div class="row"><div><h1 id="status"></h1><p id="until"></p></div><button class="stop">Stop access</button></div><p id="info"></p>' +
    check +
    '<a id="jump" href="#requests" hidden>Review pending steps ↓</a><p role="alert" id="message"></p>'
  const stop = panel.querySelector('button')
  stop.onclick = () => post('stop', {}, stop)
  $('ask').onchange = async (e) => {
    const box = e.target
    if (!(await post('ask-each', { askEach: box.checked }, box)))
      box.checked = state.askEach
  }
  activity.innerHTML =
    '<div id="requests" aria-live="polite"></div><h2>Activity</h2><article class="empty">No activity yet<p>Each step will appear here.</p></article><div id="history"></div>'
}
function add(parent, tag, value, cls = '') {
  const node = document.createElement(tag)
  node.textContent = value
  node.className = cls
  parent.append(node)
  return node
}
function item(i) {
  const card = document.createElement('article')
  const asking = i.state === 'asking'
  const statuses = {
    ok: i.exit ? 'Reported a problem' : 'Done',
    denied: 'Declined',
    timeout: 'Timed out',
    cancelled: 'Cancelled',
    error: 'Failed',
    rolled_back: 'Undone after connection loss',
  }
  const line = add(card, 'div', '', 'row')
  add(
    line,
    'span',
    asking
      ? 'Approval needed'
      : i.state === 'running'
        ? 'In progress'
        : statuses[i.status] || 'Finished',
    'tag' +
      (i.state === 'done' && (i.status !== 'ok' || i.exit) ? ' warn' : ''),
  )
  add(line, 'small', clock(i.time))
  const action = {
    exec: 'Run a command',
    put: 'Save a file to this computer',
    get: 'Copy a file from this computer',
  }[i.kind]
  add(card, 'strong', i.why || action)
  if (i.admin)
    add(
      card,
      'p',
      'Administrator access required. Your computer will ask for approval or a password.',
      'warn',
    )
  const details = add(card, 'details', '')
  details.open = asking
  add(details, 'summary', action)
  add(details, 'pre', i.kind === 'exec' ? i.cmd : i.path).tabIndex = 0
  if (i.kind !== 'exec')
    add(details, 'small', i.size.toLocaleString() + ' bytes')
  if (i.rollback) {
    add(details, 'small', 'Command to undo this change')
    add(details, 'pre', i.rollback).tabIndex = 0
  }
  if (i.state === 'done' && i.status === 'ok' && i.kind === 'exec')
    add(
      details,
      'small',
      'Exit code ' +
        i.exit +
        (i.exit ? ' · This can be normal for a check.' : ''),
    )
  if (i.error) add(card, 'p', i.error, 'warn')
  if (asking) {
    card.className = 'ask'
    const buttons = add(card, 'div', '', 'row space')
    for (const allow of [false, true]) {
      const button = add(
        buttons,
        'button',
        allow ? 'Allow step' : 'Decline',
        allow ? 'primary' : '',
      )
      button.onclick = async () => {
        for (const b of buttons.children) b.disabled = true
        const ok = await post('decide', { id: i.id, allow }, button)
        for (const b of buttons.children) b.disabled = ok
      }
    }
  }
  return card
}
const cards = new Map()
function render(s) {
  if (phase === 'ended') return
  const changed = phase !== s.phase
  state = s
  phase = s.phase
  if (changed) error.textContent = ''
  if (phase === 'ended' || phase === 'start') {
    main.className = ''
    activity.replaceChildren()
    cards.clear()
    if (phase === 'start') {
      if (changed) start(s)
      $('who').textContent = s.operator || 'your helper'
      error.textContent = s.error || ''
      return
    }
    events.close()
    panel.innerHTML =
      hero +
      '<h1>Access has ended</h1><p id="reason"></p><p>You can close this page and delete the PatchIn download.</p>'
    $('reason').textContent = s.endReason
      ? s.endReason.charAt(0).toUpperCase() + s.endReason.slice(1)
      : ''
    return
  }
  if (!$('status')) live()
  const retry = phase === 'reconnecting'
  $('status').textContent = retry
    ? 'Reconnecting…'
    : phase === 'connecting'
      ? 'Connecting…'
      : 'Connected to ' + (s.operator || 'your helper')
  $('until').textContent =
    phase === 'connecting'
      ? 'Setting up access…'
      : 'Access ends at ' + clock(s.until)
  $('info').textContent =
    (retry
      ? 'Access is still allowed. PatchIn will retry automatically. '
      : '') + 'Closing this page ends access after 15 seconds.'
  $('ask').checked = s.askEach
  $('ask').disabled = phase !== 'connected'
  const items = s.items || []
  $('jump').hidden = !items.some((i) => i.state === 'asking')
  const ids = new Set(items.map((i) => i.id))
  for (const [id, entry] of cards)
    if (!ids.has(id)) {
      entry.node.remove()
      cards.delete(id)
    }
  for (const i of items) {
    const old = cards.get(i.id)
    const key = JSON.stringify(i)
    if (old?.key === key) continue
    const node = item(i)
    const parent = $(i.state === 'asking' ? 'requests' : 'history')
    if (old?.node.parentNode === parent) {
      node.querySelector('details').open =
        old.node.querySelector('details').open
      old.node.replaceWith(node)
    } else {
      old?.node.remove()
      parent.prepend(node)
    }
    cards.set(i.id, { key, node })
  }
  activity.querySelector('.empty').hidden = !!$('history').childElementCount
}
const events = new EventSource('/api/events?t=' + encodeURIComponent(token))
events.onmessage = (e) => {
  clearTimeout(lost)
  lost = null
  render(JSON.parse(e.data))
}
events.onerror = () => {
  if (phase !== 'ended' && !lost)
    lost = setTimeout(
      () =>
        render({ phase: 'ended', endReason: 'The PatchIn app has closed.' }),
      5500,
    )
}
