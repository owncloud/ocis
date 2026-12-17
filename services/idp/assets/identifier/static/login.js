(function() {
  var form = document.getElementById("login-form");
  var errorEl = document.getElementById("oc-login-error-message");
  var btnEl = document.getElementById("submit-btn");

  var MSG_REQUIRED = form.dataset.msgRequired;
  var MSG_INVALID = form.dataset.msgInvalid;
  var MSG_FAILED = form.dataset.msgFailed;
  var MSG_TIMEOUT = form.dataset.msgTimeout;
  var MSG_DEFAULT = form.dataset.msgDefault;
  var MSG_SIGNING_IN = form.dataset.msgSigningIn;
  var MSG_SIGN_IN = form.dataset.msgSignIn;

  var pathPrefix = document.currentScript.dataset.pathPrefix;
  var apiBase = pathPrefix + "/identifier";
  var xsrf = "1";

  var params = new URLSearchParams(window.location.search);
  function qs(name) { return params.get(name) || ""; }

  function helloRequest() {
    return {
      state: qs("state"),
      flow: qs("flow") || "oidc",
      scope: qs("scope"),
      prompt: qs("prompt"),
      client_id: qs("client_id"),
      redirect_uri: qs("redirect_uri"),
      id_token_hint: qs("id_token_hint"),
      max_age: qs("max_age")
    };
  }

  // A request that gets no answer (server down, connection dropped by a firewall)
  // must end in an error message instead of leaving the form waiting forever.
  var REQUEST_TIMEOUT_MS = 30000;

  // fetchApi rejects only when no answer arrived, with err.kind set to "timeout"
  // (no answer within REQUEST_TIMEOUT_MS) or "network" (the request never reached
  // the server). Any other error in the caller's code has no kind.
  function fetchApi(path, body) {
    var controller = typeof AbortController === "function" ? new AbortController() : null;
    var timedOut = false;
    var timer = controller ? setTimeout(function() { timedOut = true; controller.abort(); }, REQUEST_TIMEOUT_MS) : null;
    return fetch(apiBase + path, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Kopano-Konnect-XSRF": xsrf
      },
      body: body ? JSON.stringify(body) : undefined,
      credentials: "same-origin",
      signal: controller?.signal
    }).catch(function(err) {
      var e = new Error(timedOut ? "request timed out" : "request failed");
      e.kind = timedOut ? "timeout" : "network";
      e.cause = err;
      throw e;
    }).finally(function() {
      if (timer) clearTimeout(timer);
    });
  }

  function parseJsonMaybe(res) {
    if (res.status === 204) return Promise.resolve(null);
    return res.text().then(function(text) {
      if (!text) return null;
      try {
        return JSON.parse(text);
      } catch (_) {
        return null;
      }
    });
  }

  var usernameEl = document.getElementById("oc-login-username");
  var passwordEl = document.getElementById("oc-login-password");

  function showError(msg) {
    errorEl.textContent = msg || MSG_DEFAULT;
    errorEl.hidden = false;
    usernameEl.classList.add("error");
    passwordEl.classList.add("error");
    usernameEl.setAttribute("aria-invalid", "true");
    passwordEl.setAttribute("aria-invalid", "true");
  }

  function hideError() {
    errorEl.hidden = true;
    usernameEl.classList.remove("error");
    passwordEl.classList.remove("error");
    usernameEl.removeAttribute("aria-invalid");
    passwordEl.removeAttribute("aria-invalid");
  }

  function setLoading(loading) {
    btnEl.disabled = loading;
    btnEl.textContent = loading ? MSG_SIGNING_IN : MSG_SIGN_IN;
  }

  function isSameOrigin(url) {
    try { return new URL(url, window.location.origin).origin === window.location.origin; }
    catch (_) { return false; }
  }

  form.addEventListener("submit", function(e) {
    e.preventDefault();
    hideError();
    setLoading(true);
    var username = usernameEl.value.trim();
    var password = passwordEl.value;
    if (!username || !password) {
      showError(MSG_REQUIRED);
      setLoading(false);
      return;
    }
    var logonBody = {
      state: helloReq.state,
      params: [username, password, "1"],
      hello: helloReq
    };
    fetchApi("/_/logon", logonBody)
      .then(function(res) {
        return parseJsonMaybe(res).then(function(data) {
          return { ok: res.ok, status: res.status, data: data };
        });
      })
      .then(function(result) {
        setLoading(false);
        if (result.ok && result.data?.success) {
          var hello = result.data.hello;
          if (hello && hello.next === 'consent') {
            var consentParams = new URLSearchParams(window.location.search);
            consentParams.set("prompt", "consent");
            window.location.href = '/signin/v1/consent?' + consentParams.toString();
            return;
          }
          var next = hello && (hello.continue_uri || hello.next);
          if (next) {
            var base = window.location.origin + pathPrefix + "/";
            var target = new URL(next, next.indexOf("http") === 0 ? undefined : base);
            var current = new URLSearchParams(window.location.search);
            current.forEach(function(v, k) { if (!target.searchParams.has(k)) target.searchParams.set(k, v); });
            var prompt = (target.searchParams.get("prompt") || "").split(" ").filter(function(p) {
              return p !== "select_account" && p !== "consent";
            }).join(" ");
            if (prompt) target.searchParams.set("prompt", prompt);
            else target.searchParams.delete("prompt");
            if (isSameOrigin(target.href)) {
              window.location.href = target.href;
            }
            return;
          }
        }
        // 204 and 401 are the IdP's answers for wrong credentials.
        if (result.status === 204 || result.status === 401 || (result.data && !result.data.success)) {
          showError(MSG_INVALID);
          return;
        }
        // The server answered, but with an error unrelated to the credentials.
        showError(MSG_DEFAULT);
      })
      .catch(function(err) {
        // Never report these as a wrong username or password.
        setLoading(false);
        if (err?.kind === "timeout") {
          showError(MSG_TIMEOUT);
        } else if (err?.kind === "network") {
          showError(MSG_FAILED);
        } else {
          // An error in this page's own code, not in the request.
          showError(MSG_DEFAULT);
        }
      });
  });

  var helloReq = helloRequest();
  var helloPrompts = (helloReq.prompt || "").split(" ");
  var hasLogin = helloPrompts.indexOf("login") !== -1;

  function showForm() {
    document.getElementById("login-form").hidden = false;
  }

  if ((helloReq.state || helloReq.client_id) && !hasLogin) {
    fetchApi("/_/hello", helloReq)
      .then(function(res) { return parseJsonMaybe(res); })
      .then(function(data) {
        if (!data || !data.success) { showForm(); return; }
        if (helloPrompts.indexOf("select_account") !== -1 && data.username) {
          window.location.href = '/signin/v1/chooseaccount' + window.location.search;
          return;
        }
        if (data.continue_uri && isSameOrigin(data.continue_uri)) {
          if (data.next === 'consent') {
            window.location.href = '/signin/v1/consent' + window.location.search;
          } else {
            window.location.href = data.continue_uri;
          }
          return;
        }
        showForm();
      })
      .catch(function() { showForm(); });
  } else {
    showForm();
  }
})();
