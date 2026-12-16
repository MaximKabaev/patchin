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
const panel = document.querySelector('#panel')
const page = document.body.dataset.page
const code = location.pathname.slice(1).toUpperCase()
const hero = '<img class="hero" src="/assets/friend.svg" alt="">'
const warning = () =>
  '<p class="note"><svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M12 2 3 6v5q0 7 9 11 9-4 9-11V6Z"/><path d="m8 11 3 3 5-5"/></svg><span>' +
  t(
    '<strong>Only continue if you asked someone you know for help.</strong> If this came out of the blue, close this page.',
    '<strong>Продолжайте, только если вы сами попросили о помощи знакомого человека.</strong> Если вы не ждали эту ссылку, закройте страницу.',
  ) +
  '</span></p>'
function show(title, description, body = '') {
  document.title = title + ' · PatchIn'
  panel.innerHTML =
    hero + '<h1>' + title + '</h1><p>' + description + '</p>' + body
}
function notice(title, description) {
  show(
    title,
    description,
    '<a class="button primary" href="/">' +
      t('Enter another code', 'Ввести другой код') +
      '</a>',
  )
}
function home() {
  show(
    t('Get help with your computer', 'Помощь с компьютером'),
    t(
      'PatchIn lets you give someone you trust temporary access to your computer. You can watch each step and stop at any time.',
      'С PatchIn вы можете на время открыть доступ к компьютеру тому, кому доверяете. Вы увидите каждый шаг и сможете в любой момент закрыть доступ.',
    ),
    '<form><label for="code">' +
      t('Your six-character code', 'Ваш код из шести символов') +
      '</label><input id="code" type="text" placeholder="K7QX4M" autocomplete="off" spellcheck="false"><button class="primary">' +
      t('Continue →', 'Продолжить →') +
      '</button></form>' +
      warning(),
  )
  const input = document.querySelector('input')
  input.oninput = () => input.setCustomValidity('')
  input.form.onsubmit = (e) => {
    e.preventDefault()
    const value = input.value.trim().toUpperCase()
    if (/^[23456789ABCDEFGHJKMNPQRSTVWXYZ]{6}$/.test(value))
      location.assign('/' + value)
    else {
      input.setCustomValidity(
        t(
          'Check the six letters and numbers in your code.',
          'Проверьте код. В нём должно быть шесть символов — букв и цифр.',
        ),
      )
      input.reportValidity()
    }
  }
}
function mobile() {
  show(
    t('Open this link on your computer', 'Откройте ссылку на компьютере'),
    t(
      'Send this link to the Mac or Windows PC that needs help. PatchIn runs there.',
      'Перешлите ссылку на тот компьютер, с которым нужна помощь. PatchIn работает на Mac и компьютерах с Windows.',
    ),
    '<input aria-label="' +
      t('Invitation link', 'Ссылка для подключения') +
      '" type="text" readonly><button class="primary">' +
      t('Copy link', 'Скопировать ссылку') +
      '</button>' +
      warning(),
  )
  const input = panel.querySelector('input')
  input.value = location.origin + '/' + code
  const copy = panel.querySelector('button')
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(input.value)
      copy.textContent = t('Link copied', 'Ссылка скопирована')
    } catch {
      input.select()
      copy.textContent = t(
        'Select Copy on your device',
        'Выберите «Скопировать»',
      )
    }
  }
  if (navigator.share) {
    const share = document.createElement('button')
    share.textContent = t('Share link', 'Поделиться ссылкой')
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
      t('<p>PatchIn for ', '<p>PatchIn для ') +
      name +
      t(
        ' is unavailable. Ask your helper for another option.</p>',
        ' сейчас недоступен. Уточните, как ещё можно подключиться.</p>',
      )
    )
  const steps = mac
    ? t(
        'Open the ZIP file if Safari hasn’t already opened it. Then open <strong>PatchIn ',
        'Откройте ZIP-архив, если Safari ещё не сделал этого. Затем откройте <strong>PatchIn ',
      ) +
      code +
      '</strong>.'
    : t(
        'Open <strong>PatchIn-',
        'В папке «Загрузки» откройте <strong>PatchIn-',
      ) +
      code +
      t('.exe</strong> in your downloads.', '.exe</strong>.')
  const unsigned = mac
    ? t(
        'On macOS 15 or later, if opening is blocked, go to <strong>System Settings → Privacy &amp; Security → Open Anyway</strong>.',
        'Если macOS 15 или новее блокирует запуск, выберите <strong>«Системные настройки» → «Конфиденциальность и безопасность» → «Все равно открыть»</strong>.',
      )
    : t(
        'If you see “Windows protected your PC”, choose <strong>More info → Run anyway</strong>.',
        'Если появится сообщение «Система Windows защитила ваш компьютер», нажмите <strong>«Подробнее» → «Выполнить в любом случае»</strong>.',
      )
  return (
    '<a class="button primary" href="/dl/' +
    code +
    '/' +
    os +
    '" download>↓ ' +
    t('Download for ', 'Скачать для ') +
    name +
    '</a><small>' +
    (file.size / 1e6).toLocaleString(lang, {
      minimumFractionDigits: 1,
      maximumFractionDigits: 1,
    }) +
    t(' MB · ', ' МБ · ') +
    (mac ? 'ZIP' : 'EXE') +
    '</small><ol><li>' +
    steps +
    t(' Keep the original name.</li>', ' Не меняйте имя файла.</li>') +
    (file.signed
      ? ''
      : t(
          '<li>This app is unsigned. Only proceed if you trust the sender. ',
          '<li>У приложения нет цифровой подписи. Продолжайте, только если доверяете отправителю. ',
        ) +
        unsigned +
        '</li>') +
    t(
      '<li>Choose a duration, then click <strong>Give access</strong>. The button shows how long access will last.</li></ol>',
      '<li>Выберите время и нажмите <strong>«Открыть доступ»</strong>. На кнопке вы увидите выбранное время.</li></ol>',
    )
  )
}
let result
async function invite() {
  try {
    const response = await fetch('/api/link/' + code)
    result =
      response.status === 429
        ? 'limited'
        : response.ok
          ? await response.json()
          : 'failed'
  } catch {
    result = 'failed'
  }
  translate()
}
function invitation(data) {
  if (data === 'limited')
    return notice(
      t('Too many attempts', 'Слишком много попыток'),
      t(
        'Wait a few minutes before trying again.',
        'Подождите несколько минут и попробуйте снова.',
      ),
    )
  if (data !== 'failed') {
    if (data.state === 'used')
      return notice(
        t('Already in use', 'Ссылка уже используется'),
        t(
          'This link is active on a computer. Ask for a new link if you need one.',
          'По этой ссылке уже открыт доступ к компьютеру. Если нужно, попросите новую ссылку.',
        ),
      )
    if (data.state === 'ended')
      return notice(
        t('Session ended', 'Сеанс завершён'),
        t(
          'Access is over. Ask your helper for a new link to start again.',
          'Доступ закрыт. Чтобы начать заново, попросите новую ссылку.',
        ),
      )
    if (data.state !== 'ready')
      return notice(
        t('Link unavailable', 'Ссылка недоступна'),
        t(
          'This link may have expired. Check the code or ask for a new link.',
          'Возможно, срок действия ссылки истёк. Проверьте код или попросите новую ссылку.',
        ),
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
      t('Get help from <span></span>', 'Вам поможет <span></span>'),
      t(
        'Download PatchIn to get help remotely. You choose how long access lasts. Downloading the app doesn’t give anyone access.',
        'Скачайте PatchIn для удалённой помощи. При скачивании доступ к компьютеру не открывается. Вы сами решите, на какое время его открыть.',
      ),
      warning() +
        download(mac ? 'mac' : 'windows', data) +
        '<details><summary>' +
        t('Using ', 'У вас ') +
        (mac ? 'Windows' : t('a Mac', 'Mac')) +
        '?</summary>' +
        download(mac ? 'windows' : 'mac', data) +
        '</details>',
    )
    panel.querySelector('h1 span').textContent = operatorName(data)
    document.title = t('Download PatchIn', 'Скачать PatchIn')
  } else {
    show(
      t('Couldn’t check your link', 'Не удалось проверить ссылку'),
      t(
        'Check your internet connection and try again.',
        'Проверьте подключение к интернету и попробуйте снова.',
      ),
      '<button class="primary">' +
        t('Try again', 'Попробовать снова') +
        '</button>',
    )
    panel.querySelector('button').onclick = invite
  }
}
function translate() {
  const input = document.getElementById('code')
  const expanded = panel.querySelector('details')?.open
  if (page === 'index') {
    home()
    if (input) document.getElementById('code').value = input.value
  } else if (page === '404')
    notice(
      t('Page not found', 'Страница не найдена'),
      t(
        'Check the link or enter the code your helper sent you.',
        'Проверьте ссылку или введите код, который вам прислали.',
      ),
    )
  else if (result) {
    invitation(result)
    if (expanded && panel.querySelector('details'))
      panel.querySelector('details').open = true
  } else panel.textContent = t('Opening PatchIn…', 'Открываем PatchIn…')
}
translate()
if (page === 'link') invite()
