const language = document.getElementById('language')
let lang =
  navigator.languages
    .map((value) => value.split('-')[0].toLowerCase())
    .find((value) => ['en', 'ru'].includes(value)) || 'en'
try {
  const saved = localStorage.getItem('patchin.language')
  if (['en', 'ru'].includes(saved)) lang = saved
} catch {}
const t = (en, ru) => (lang === 'ru' ? ru : en)
function operatorName(data) {
  return (
    (lang === 'ru' && data.operatorRu) ||
    data.operator ||
    t('your helper', 'тот, к кому вы обратились')
  )
}
function setLanguage() {
  document.documentElement.lang = lang
  language.lang = t('ru', 'en')
  language.textContent = t('Русский', 'English')
}
language.onclick = () => {
  lang = language.lang
  try {
    localStorage.setItem('patchin.language', lang)
  } catch {}
  setLanguage()
  translate()
}
setLanguage()
const token = new URLSearchParams(location.search).get('t') || ''
const main = document.querySelector('main')
const panel = document.querySelector('#panel')
const error = document.querySelector('#error')
const hero = '<img class="hero" src="/assets/friend.svg" alt="">'
const check = () =>
  '<label class="check"><input type="checkbox" id="ask">' +
  t('Ask me before every step', 'Спрашивать меня перед каждым шагом') +
  '</label>'
const activity = document.createElement('div')
activity.id = 'activity'
main.append(activity)
const $ = (id) => document.getElementById(id)
let phase, state, lost, stateError
let issue = ''
function showError(code) {
  issue = code
  const messages = {
    bad_code: t(
      'Check the six letters and numbers in your code.',
      'Проверьте код. В нём должно быть шесть символов — букв и цифр.',
    ),
    link_missing: t(
      'Link not found. Check the code or ask for a new link.',
      'Ссылка не найдена. Проверьте код или попросите новую ссылку.',
    ),
    link_expired: t(
      'This link has expired. Ask for a new link.',
      'Срок действия ссылки истёк. Попросите новую ссылку.',
    ),
    link_ended: t(
      'This session has ended. Ask for a new link.',
      'Сеанс завершён. Попросите новую ссылку.',
    ),
    link_used: t(
      'This link is already in use on a computer. Ask for a new link.',
      'По этой ссылке уже открыт доступ к компьютеру. Попросите новую ссылку.',
    ),
    unreachable: t(
      'Couldn’t reach PatchIn. Check your internet connection and try again.',
      'Не удалось подключиться к PatchIn. Проверьте подключение к интернету и попробуйте снова.',
    ),
    already_allowed: t(
      'Access has already been granted.',
      'Доступ уже открыт.',
    ),
    not_waiting: t(
      'This step no longer needs your approval.',
      'Этот шаг больше не требует подтверждения.',
    ),
    bad_request: t(
      'Check your entries and try again.',
      'Проверьте введённые данные и попробуйте снова.',
    ),
  }
  const target = $('message') || error
  target.textContent = !code
    ? ''
    : Object.hasOwn(messages, code)
      ? messages[code]
      : t(
          'Something went wrong. Please try again.',
          'Что-то пошло не так. Попробуйте снова.',
        )
}
function reason(code) {
  const reasons = {
    stopped: t('You stopped access.', 'Вы закрыли доступ.'),
    time_up: t('Time is up.', 'Время доступа истекло.'),
    operator: t(
      'Your helper ended the session.',
      'Сеанс завершён с другой стороны.',
    ),
    page_closed: t('The page was closed.', 'Страница была закрыта.'),
    closed: t(
      'This session is no longer available.',
      'Этот сеанс больше недоступен.',
    ),
  }
  return Object.hasOwn(reasons, code) ? reasons[code] : ''
}
async function post(action, body, control) {
  control.disabled = true
  showError('')
  try {
    const res = await fetch('/api/' + action, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Patchin-Token': token },
      body: JSON.stringify(body),
    })
    if (!res.ok) showError((await res.json()).error || 'unknown')
    else return true
  } catch {
    showError('unreachable')
  } finally {
    control.disabled = false
  }
  return false
}
function start(s) {
  panel.innerHTML =
    hero +
    t(
      '<h1>Give <span id="who"></span> access to this computer?</h1>',
      '<h1>Открыть доступ к этому компьютеру?</h1><p>Доступ получит <strong id="who"></strong></p>',
    ) +
    '<p id="device"></p><p>' +
    t(
      'This gives your helper the same permissions you have to run commands, read and copy files, and make changes. You can watch every step here and stop access at any time.',
      'Можно будет выполнять команды, читать и копировать файлы и вносить изменения с теми же правами, что и у вас. Здесь вы увидите каждый шаг и сможете в любой момент закрыть доступ.',
    ) +
    '</p><form><label for="code">' +
    t('Session code', 'Код сеанса') +
    '</label><input id="code" type="text" autocomplete="off" spellcheck="false"><div class="row space"><label for="duration">' +
    t('Access ends automatically after', 'Доступ закроется сам через') +
    '</label><select id="duration"><option value="30">' +
    t('30 minutes', '30 минут') +
    '</option><option value="60" selected>' +
    t('1 hour', '1 час') +
    '</option><option value="240">' +
    t('4 hours', '4 часа') +
    '</option></select></div>' +
    check() +
    '<small>' +
    t(
      'Only continue if you know this person and asked them for help.',
      'Продолжайте, только если вы знаете этого человека и сами попросили о помощи.',
    ) +
    '</small><button class="primary"></button></form>'
  $('device').textContent = [s.computer, s.os].filter(Boolean).join(' · ')
  $('code').value = s.code || ''
  $('ask').checked = s.askEach
  const button = panel.querySelector('button')
  $('duration').onchange = () =>
    (button.textContent =
      t('Give access for ', 'Открыть доступ на ') +
      $('duration').selectedOptions[0].text)
  $('duration').onchange()
  $('code').form.onsubmit = (e) => {
    e.preventDefault()
    const code = $('code').value.trim().toUpperCase()
    if (!/^[23456789ABCDEFGHJKMNPQRSTVWXYZ]{6}$/.test(code)) {
      showError('bad_code')
      $('code').focus()
      return
    }
    post(
      'allow',
      {
        code,
        lang,
        minutes: Number($('duration').value),
        askEach: $('ask').checked,
      },
      button,
    )
  }
}
function clock(time) {
  return new Date(time).toLocaleTimeString(lang, {
    hour: 'numeric',
    minute: '2-digit',
  })
}
function live() {
  main.className = 'live'
  panel.innerHTML =
    '<div class="row"><div><h1 id="status"></h1><p id="until"></p></div><button class="stop">' +
    t('Stop access', 'Закрыть доступ') +
    '</button></div><p id="info"></p>' +
    check() +
    '<a id="jump" href="#requests" hidden>' +
    t('Review pending steps ↓', 'Посмотреть, что нужно подтвердить ↓') +
    '</a><p role="alert" id="message"></p>'
  const stop = panel.querySelector('button')
  stop.onclick = () => post('stop', {}, stop)
  $('ask').onchange = async (e) => {
    const box = e.target
    if (!(await post('ask-each', { askEach: box.checked }, box)))
      box.checked = state.askEach
  }
  activity.innerHTML =
    '<div id="requests" aria-live="polite"></div><h2>' +
    t('Activity', 'Ход работы') +
    '</h2><article class="empty">' +
    t('No activity yet', 'Пока ничего не произошло') +
    '<p>' +
    t('Each step will appear here.', 'Здесь вы увидите каждый шаг.') +
    '</p></article><div id="history"></div>'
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
    ok: i.exit
      ? t('Reported a problem', 'Команда сообщила о проблеме')
      : t('Done', 'Готово'),
    denied: t('Declined', 'Отклонено'),
    timeout: t('Timed out', 'Время ожидания истекло'),
    cancelled: t('Cancelled', 'Отменено'),
    error: t('Failed', 'Ошибка'),
    rolled_back: t(
      'Undone after connection loss',
      'Изменения отменены из-за потери связи',
    ),
  }
  const line = add(card, 'div', '', 'row')
  add(
    line,
    'span',
    asking
      ? t('Approval needed', 'Нужно ваше разрешение')
      : i.state === 'running'
        ? t('In progress', 'Выполняется')
        : statuses[i.status] || t('Finished', 'Завершено'),
    'tag' +
      (i.state === 'done' && (i.status !== 'ok' || i.exit) ? ' warn' : ''),
  )
  add(line, 'small', clock(i.time))
  const action = {
    exec: t('Run a command', 'Выполнить команду'),
    put: t('Save a file to this computer', 'Сохранить файл на этом компьютере'),
    get: t(
      'Copy a file from this computer',
      'Скопировать файл с этого компьютера',
    ),
  }[i.kind]
  add(card, 'strong', i.why || action)
  if (i.admin)
    add(
      card,
      'p',
      t(
        'Administrator access required. Your computer will ask for approval or a password.',
        'Нужны права администратора. Компьютер попросит подтвердить действие или ввести пароль.',
      ),
      'warn',
    )
  const details = add(card, 'details', '')
  details.open = asking
  add(details, 'summary', action)
  add(details, 'pre', i.kind === 'exec' ? i.cmd : i.path).tabIndex = 0
  if (i.kind !== 'exec')
    add(
      details,
      'small',
      new Intl.NumberFormat(lang, {
        style: 'unit',
        unit: 'byte',
        unitDisplay: 'long',
      }).format(i.size),
    )
  if (i.rollback) {
    add(
      details,
      'small',
      t('Command to undo this change', 'Команда для отмены изменения'),
    )
    add(details, 'pre', i.rollback).tabIndex = 0
  }
  if (i.state === 'done' && i.status === 'ok' && i.kind === 'exec')
    add(
      details,
      'small',
      t('Exit code ', 'Код завершения ') +
        i.exit +
        (i.exit
          ? t(
              ' · This can be normal for a check.',
              ' · При проверке такой результат бывает нормальным.',
            )
          : ''),
    )
  if (i.status === 'error' && i.error) add(card, 'p', i.error, 'warn')
  if (asking) {
    card.className = 'ask'
    const buttons = add(card, 'div', '', 'row space')
    for (const allow of [false, true]) {
      const button = add(
        buttons,
        'button',
        allow ? t('Allow step', 'Разрешить') : t('Decline', 'Отклонить'),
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
function render(s, translating = false) {
  if (phase === 'ended' && !translating) return
  const changed = phase !== s.phase
  state = s
  phase = s.phase
  if (changed) showError('')
  if (phase === 'ended' || phase === 'start') {
    main.className = ''
    activity.replaceChildren()
    cards.clear()
    if (phase === 'start') {
      if (changed || translating) start(s)
      $('who').textContent = operatorName(s)
      showError(s.error || '')
      return
    }
    events.close()
    panel.innerHTML =
      hero +
      '<h1>' +
      t('Access has ended', 'Доступ закрыт') +
      '</h1><p id="reason"></p><p>' +
      t(
        'You can close this page and delete the PatchIn download.',
        'Теперь можно закрыть страницу и удалить скачанный файл PatchIn.',
      ) +
      '</p>'
    $('reason').textContent = s.appClosed
      ? t('The PatchIn app has closed.', 'Приложение PatchIn закрылось.')
      : reason(s.endReason)
    return
  }
  if (!$('status') || translating) live()
  if (s.error || stateError) showError(s.error || '')
  stateError = s.error
  const retry = phase === 'reconnecting'
  $('status').textContent = retry
    ? t('Reconnecting…', 'Восстанавливаем связь…')
    : phase === 'connecting'
      ? t('Connecting…', 'Подключаемся…')
      : t('Connected to ', 'Доступ открыт · ') + operatorName(s)
  $('until').textContent =
    phase === 'connecting'
      ? t('Setting up access…', 'Открываем доступ…')
      : t('Access ends at ', 'Доступ до ') + clock(s.until)
  $('info').textContent =
    (retry
      ? t(
          'Access is still allowed. PatchIn will retry automatically. ',
          'Доступ по-прежнему открыт. PatchIn попробует подключиться снова. ',
        )
      : '') +
    t(
      'Closing this page ends access after 15 seconds.',
      'Если вы закроете страницу, доступ прекратится через 15 секунд.',
    )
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
function translate() {
  if (!state) {
    panel.textContent = t('Opening PatchIn…', 'Открываем PatchIn…')
    return
  }
  const code = $('code')?.value
  const duration = $('duration')?.value
  const checked = $('ask')?.checked
  const previousIssue = issue
  const expanded = new Map(
    Array.from(cards, ([id, entry]) => [
      id,
      entry.node.querySelector('details').open,
    ]),
  )
  cards.clear()
  render(state, true)
  if (duration) {
    $('code').value = code
    $('duration').value = duration
    $('duration').onchange()
  }
  if ($('ask')) $('ask').checked = checked
  for (const [id, open] of expanded)
    cards.get(id).node.querySelector('details').open = open
  showError(previousIssue)
}
translate()
const events = new EventSource('/api/events?t=' + encodeURIComponent(token))
events.onmessage = (e) => {
  clearTimeout(lost)
  lost = null
  render(JSON.parse(e.data))
}
events.onerror = () => {
  if (phase !== 'ended' && !lost)
    lost = setTimeout(() => render({ phase: 'ended', appClosed: true }), 5500)
}
