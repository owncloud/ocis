'use strict'

const $ = (sel) => document.querySelector(sel)
const form = $('#setup')
let state = null
let checked = false
let extensions = null // whether stable supports App Store extensions, from /api/extensions

async function api(path, body) {
  const opts = body === undefined ? {} : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  }
  const res = await fetch(path, opts)
  if (res.status === 403) throw new Error('This setup session is not valid any more. Open the link shown in the terminal again.')
  const data = res.status === 204 ? {} : await res.json()
  if (!res.ok && !data.errors) throw new Error(data.error || `Request failed (${res.status})`)
  return data
}

function radio(name) {
  const el = form.querySelector(`input[name="${name}"]:checked`)
  return el ? el.value : ''
}

function setRadio(name, value) {
  const el = form.querySelector(`input[name="${name}"][value="${value}"]`)
  if (el) el.checked = true
}

function readForm() {
  const access = radio('access')
  const domain = { internet: $('#domain-internet'), local: $('#domain-local'), proxy: $('#domain-proxy') }[access]?.value || ''
  const runtime = radio('runtime')
  const docker = runtime === 'docker'
  return {
    runtime,
    access,
    domain: domain.trim(),
    email: form.email.value.trim(),
    office: docker ? radio('office') : 'none',
    search: docker && form.search.checked,
    antivirus: docker && form.antivirus.checked,
    vault: docker && form.vault.checked,
    extensions: form.extensions.checked,
    mail: form.mail.checked,
    smtpHost: form.smtpHost.value.trim(),
    smtpPort: parseInt(form.smtpPort.value, 10) || 0,
    smtpEncryption: form.smtpEncryption.value,
    smtpSender: form.smtpSender.value.trim(),
    smtpUsername: form.smtpUsername.value.trim(),
    smtpPassword: form.smtpPassword.value,
    accountEditLink: docker && form.vault.checked ? '' : form.accountEditLink.value.trim(),
    proxy: radio('proxy'),
    channel: docker ? radio('channel') : 'stable',
    // the HTTP port is fixed to 80 for Let's Encrypt
    httpPort: access === 'internet' ? 80 : parseInt(form.httpPort.value, 10) || 0,
    httpsPort: access === 'proxy' ? parseInt($('#proxyHttpsPort').value, 10) || 0 : parseInt(form.httpsPort.value, 10) || 0,
    collaboraPort: parseInt(form.collaboraPort.value, 10) || 0,
    onlyofficePort: parseInt(form.onlyofficePort.value, 10) || 0,
    keycloakPort: parseInt(form.keycloakPort.value, 10) || 0,
    dataDir: form.dataDir.value.trim(),
    adminPassword: state.adminPasswordFixed ? '' : form.adminPassword.value
  }
}

function fillForm(f) {
  setRadio('runtime', f.runtime)
  setRadio('access', f.access)
  $('#domain-local').value = state.detectedAddress
  if (f.access === 'internet') $('#domain-internet').value = f.domain
  else if (f.access === 'proxy') $('#domain-proxy').value = f.domain
  else $('#domain-local').value = f.domain || state.detectedAddress
  $('#proxyHttpsPort').value = f.httpsPort || 443
  form.email.value = f.email
  setRadio('office', f.office)
  form.search.checked = f.search
  form.antivirus.checked = f.antivirus
  form.vault.checked = f.vault
  form.extensions.checked = f.extensions
  form.mail.checked = f.mail
  form.smtpHost.value = f.smtpHost
  form.smtpPort.value = f.smtpPort || 587
  form.smtpEncryption.value = f.smtpEncryption || 'starttls'
  form.smtpSender.value = f.smtpSender
  form.smtpUsername.value = f.smtpUsername
  if (state.hasSmtpPassword) form.smtpPassword.placeholder = 'unchanged'
  form.accountEditLink.value = f.accountEditLink
  setRadio('proxy', f.proxy)
  setRadio('channel', f.channel)
  for (const k of ['httpPort', 'httpsPort', 'collaboraPort', 'onlyofficePort', 'keycloakPort']) form[k].value = f[k]
  form.dataDir.value = f.dataDir
}

// docker-only features count as off when running without Docker
function checkedFeature(name) {
  if (['vault', 'search', 'antivirus'].includes(name) && radio('runtime') !== 'docker') return false
  return form[name].checked
}

// show/hide blocks with data-show: space-separated rules that must all hold,
// each "name", "!name", "name=value" or "name!=value"
function ruleHolds(rule) {
  if (rule.includes('!=')) {
    const [name, value] = rule.split('!=')
    return radio(name) !== value
  }
  if (rule.includes('=')) {
    const [name, value] = rule.split('=')
    return radio(name) === value
  }
  if (rule.startsWith('!')) return !checkedFeature(rule.slice(1))
  return checkedFeature(rule)
}

function updateVisibility() {
  document.querySelectorAll('[data-show]').forEach((el) => {
    el.hidden = !el.dataset.show.split(' ').every(ruleHolds)
  })
}

// the stable version may not include App Store extensions yet
function updateExtensionsNote() {
  const note = $('#extensions-note')
  const docker = radio('runtime') === 'docker'
  const stable = !docker || radio('channel') === 'stable'
  let text = ''
  if (form.extensions.checked && stable && extensions) {
    if (extensions.support === 'no') {
      text = `Stable oCIS ${extensions.version} does not include App Store extensions. The setting is saved and takes effect once oCIS runs a version that has them. Updates stay on the same major version, see "oCIS versions" in the README.`
      if (docker) text += ' The "Latest" version has them.'
    } else if (extensions.support === 'unknown') {
      text = 'Could not check whether stable oCIS includes App Store extensions.'
      if (docker) text += ' The "Latest" version has them.'
    }
  }
  note.textContent = text
  note.hidden = !text
}

async function loadExtensionsSupport() {
  if (extensions) return
  try {
    extensions = await api('/api/extensions')
  } catch (e) {
    extensions = { support: 'unknown' }
  }
  updateExtensionsNote()
}

function showErrors(list) {
  const box = $('#errors')
  box.replaceChildren()
  if (!list || !list.length) { box.hidden = true; return }
  const p = document.createElement('p')
  p.textContent = 'Please fix the following:'
  const ul = document.createElement('ul')
  list.forEach((e) => { const li = document.createElement('li'); li.textContent = e; ul.append(li) })
  box.append(p, ul)
  box.hidden = false
}

function showChecks(checks) {
  const ul = $('#checks')
  ul.replaceChildren()
  const labels = { ok: 'OK', warn: 'Note', fail: 'Problem' }
  checks.forEach((c) => {
    const li = document.createElement('li')
    li.className = c.status
    const s = document.createElement('span')
    s.className = 'status'
    s.textContent = labels[c.status]
    li.append(s, `${c.name}: ${c.message}`)
    ul.append(li)
  })
}

async function runCheck() {
  const btn = $('#btn-check')
  btn.disabled = true
  btn.textContent = 'Checking…'
  $('#btn-install').disabled = true
  try {
    const data = await api('/api/check', readForm())
    if (data.errors) {
      showErrors(data.errors)
      showChecks([])
      return
    }
    showErrors([])
    showChecks(data.checks)
    const failed = data.checks.some((c) => c.status === 'fail')
    checked = !failed
    $('#btn-install').disabled = failed
    $('#btn-install').textContent = state.existing ? 'Apply changes' : 'Install'
    if (failed) showErrors(['Some checks failed – fix the problems listed below and check again.'])
  } catch (e) {
    showErrors([e.message])
  } finally {
    btn.disabled = false
    btn.textContent = 'Check this computer'
  }
}

function invalidateCheck() {
  if (!checked) return
  checked = false
  $('#btn-install').disabled = true
  showChecks([])
}

let nextLine = 0
async function install(ev) {
  ev.preventDefault()
  if (!checked) return
  try {
    const data = await api('/api/install', readForm())
    if (data.errors) { showErrors(data.errors); return }
  } catch (e) {
    showErrors([e.message])
    return
  }
  showProgress()
}

function showProgress() {
  form.hidden = true
  $('#progress').hidden = false
  $('#install-error').hidden = true
  $('#btn-back').hidden = true
  $('#progress-title').textContent = state.existing ? 'Applying changes…' : 'Installing…'
  $('#log').textContent = ''
  nextLine = 0
  poll()
}

async function poll() {
  let data
  try {
    data = await api(`/api/progress?from=${nextLine}`)
  } catch (e) {
    setTimeout(poll, 3000)
    return
  }
  const lines = data.lines || []
  const log = $('#log')
  if (lines.length) {
    log.textContent += lines.join('\n') + '\n'
    log.scrollTop = log.scrollHeight
    nextLine = data.next
  }
  if (!data.done) { setTimeout(poll, 1500); return }
  if (data.error) {
    $('#progress-title').textContent = 'Something went wrong'
    const box = $('#install-error')
    box.textContent = data.error
    box.hidden = false
    $('#btn-back').hidden = false
    return
  }
  showDone(data)
}

function showDone(data) {
  const r = data.result
  $('#progress').hidden = true
  $('#done').hidden = false
  const a = $('#res-url')
  a.href = r.url
  a.textContent = r.url
  $('#res-user').textContent = r.adminUser
  const pw = $('#res-password')
  if (r.adminPasswordUnknown) {
    pw.textContent = 'the one of the earlier installation in this data folder (see the note below).'
  } else if (r.adminPassword && r.adminPasswordChosen) {
    pw.textContent = 'the one you chose.'
  } else if (r.adminPassword) {
    const code = document.createElement('code')
    code.textContent = r.adminPassword
    pw.replaceChildren(code, r.firstInstall
      ? ' – write it down and change it after the first login.'
      : ' – the initial password. If you changed it in oCIS, use your own.')
  } else if (data.passwordInTerminal) {
    pw.textContent = 'shown in the terminal where you started the installer (not sent over this unencrypted connection).'
  } else {
    pw.textContent = 'unchanged'
  }
  $('#res-selfsigned').hidden = !r.selfSigned
  if (r.selfSigned && r.officeUrl) {
    const o = $('#res-office-url')
    o.href = r.officeUrl
    o.textContent = r.officeUrl
    $('#res-office-cert').hidden = false
  }
  if (r.nginxConfig) {
    $('#res-nginx-path').textContent = r.nginxConfig
    $('#res-nginx-ok-path').textContent = r.nginxConfig
    $('#res-nginx-cmd').textContent = `sudo cp ${r.nginxConfig} /etc/nginx/conf.d/ocis.conf\nsudo nginx -t && sudo systemctl reload nginx`
    $('#res-nginx').hidden = r.reachable || r.nginxChanged
    $('#res-nginx-changed').hidden = !r.nginxChanged
    $('#res-nginx-ok').hidden = !r.reachable || r.nginxChanged
  }
  if (r.keycloakUrl) {
    const k = $('#res-keycloak')
    k.textContent = `Keycloak admin console: ${r.keycloakUrl} (user "admin", password KEYCLOAK_ADMIN_PASSWORD in .env).`
    k.hidden = false
  }
  const notes = $('#res-notes')
  notes.replaceChildren()
  ;(r.notes || []).forEach((n) => { const li = document.createElement('li'); li.textContent = n; notes.append(li) })
  $('#res-dir').textContent = `${state.dir}/.env`
  $('#done h2').focus()
}

async function init() {
  try {
    state = await api('/api/state')
  } catch (e) {
    document.body.textContent = e.message
    return
  }
  $('#detected').textContent = state.detectedAddress
  if (state.dockerMissing) {
    $('#docker-missing').hidden = false
    $('#docker-hint').textContent = state.os === 'linux'
      ? 'Install Docker first (curl -fsSL https://get.docker.com | sudo sh), then start the installer again.'
      : 'Install Docker Desktop first (docker.com), then start the installer again.'
  }
  $('#sudo-hint').hidden = state.os !== 'linux'
  $('#dataDirExample').textContent = state.os === 'darwin' ? '/Volumes/MyDrive/ocis' : '/mnt/bigdisk/ocis'
  const showDataDir = () => {
    const v = form.dataDir.value.trim()
    let p = state.dataDirResolved
    if (v.startsWith('/')) p = v
    else if (v.startsWith('~/')) p = 'your home folder/' + v.slice(2)
    else if (v) p = state.dir + '/' + v.replace(/^\.\//, '')
    $('#dataDirResolved').textContent = p
  }
  form.dataDir.addEventListener('input', showDataDir)
  $('#admin-password-field').hidden = state.adminPasswordFixed
  if (state.existing) {
    $('#intro').textContent = `Change the settings of your installation in ${state.dir}.`
    form.dataDir.disabled = true
    $('#dataDirHint').textContent = 'Your files stay where they are. To move them, see "Files and folders" in the README.'
    $('#btn-install').textContent = 'Apply changes'
  }
  fillForm(state.form)
  showDataDir()
  updateVisibility()
  const onExtensions = () => {
    if (form.extensions.checked) loadExtensionsSupport()
    updateExtensionsNote()
  }
  onExtensions()
  form.addEventListener('change', () => { updateVisibility(); onExtensions(); invalidateCheck() })
  form.addEventListener('input', invalidateCheck)
  $('#btn-check').addEventListener('click', runCheck)
  document.querySelectorAll('a.more').forEach((a) => a.addEventListener('click', () => {
    // a link inside a label does not select its option, and the help is
    // hidden until that option is selected
    const input = a.closest('label')?.querySelector('input')
    if (input && !input.checked) {
      input.checked = true
      input.dispatchEvent(new Event('change', { bubbles: true }))
    }
    const d = document.querySelector(a.getAttribute('href'))
    if (d) d.open = true
  }))
  form.addEventListener('submit', install)
  $('#btn-back').addEventListener('click', () => { $('#progress').hidden = true; form.hidden = false })
  $('#btn-finish').addEventListener('click', async () => {
    await api('/api/finish', {}).catch(() => {})
    document.body.replaceChildren(Object.assign(document.createElement('main'), { textContent: 'Setup page closed. You can close this tab.' }))
  })
  if (state.running) showProgress() // the page was reloaded during an installation
}

init()
