(function() {
  var errorEl = document.getElementById("oc-chooseaccount-error");
  var bodyEl = document.getElementById("chooseaccount-body");
  var avatarEl = document.getElementById("avatar-current");
  var labelEl = document.getElementById("label-current");
  var itemCurrent = document.getElementById("item-current");
  var itemOther = document.getElementById("item-other");

  var pathPrefix = document.currentScript.dataset.pathPrefix;
  var apiBase = pathPrefix + "/identifier";
  var xsrf = "1";

  var params = new URLSearchParams(window.location.search);
  function qs(name) { return params.get(name) || ""; }

  function fetchApi(path, body) {
    return fetch(apiBase + path, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Kopano-Konnect-XSRF": xsrf
      },
      body: body ? JSON.stringify(body) : undefined,
      credentials: "same-origin"
    });
  }

  function parseJsonMaybe(res) {
    if (res.status === 204) return Promise.resolve(null);
    return res.text().then(function(text) {
      if (!text) return null;
      try { return JSON.parse(text); } catch (_) { return null; }
    });
  }

  function showError(msg) {
    errorEl.textContent = msg || "An error occurred.";
    errorEl.hidden = false;
  }

  function isSameOrigin(url) {
    try { return new URL(url, window.location.origin).origin === window.location.origin; }
    catch (_) { return false; }
  }

  function onKeyActivate(el, handler) {
    el.addEventListener("keydown", function(e) {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        handler();
      }
    });
  }

  var helloReq = {
    state: qs("state"),
    flow: qs("flow") || "oidc",
    scope: qs("scope"),
    prompt: qs("prompt"),
    client_id: qs("client_id"),
    redirect_uri: qs("redirect_uri"),
    id_token_hint: qs("id_token_hint"),
    max_age: qs("max_age")
  };

  function resetSignInState() {
    showError("Could not sign in. Please try again.");
    itemCurrent.style.opacity = "";
    itemOther.style.pointerEvents = "";
  }

  fetchApi("/_/hello", helloReq)
    .then(function(res) { return parseJsonMaybe(res); })
    .then(function(data) {
      if (!data || !data.success || !data.username) {
        window.location.href = pathPrefix + '/identifier' + window.location.search;
        return;
      }
      avatarEl.textContent = data.username.charAt(0).toUpperCase();
      labelEl.textContent = data.username;
      bodyEl.hidden = false;

      // "Continue as current user" — mode=0 logon (cookie re-auth, no password)
      function activateCurrent() {
        itemCurrent.style.opacity = "0.5";
        itemOther.style.pointerEvents = "none";
        fetchApi("/_/logon", { state: helloReq.state, params: [data.username, "", "0"], hello: helloReq })
          .then(function(res) {
            return parseJsonMaybe(res).then(function(d) {
              return { ok: res.ok, data: d };
            });
          })
          .then(function(result) {
            if (result.ok && result.data && result.data.success) {
              var hello = result.data.hello;
              if (hello && hello.next === 'consent') {
                var consentParams = new URLSearchParams(window.location.search);
                consentParams.set("prompt", "consent");
                window.location.href = pathPrefix + '/consent?' + consentParams.toString();
                return;
              }
              var next = hello && (hello.continue_uri || hello.next);
              if (next && isSameOrigin(next)) {
                window.location.href = next;
                return;
              }
            }
            resetSignInState();
          })
          .catch(resetSignInState);
      }
      itemCurrent.addEventListener("click", activateCurrent);
      onKeyActivate(itemCurrent, activateCurrent);
    })
    .catch(function() {
      window.location.href = pathPrefix + '/identifier' + window.location.search;
    });

  // "Use another account" — invalidate current session then go to login form
  function activateOther() {
    var loginParams = new URLSearchParams(window.location.search);
    loginParams.set("prompt", "login");
    loginParams.delete("flow");
    var target = pathPrefix + '/identifier?' + loginParams.toString();
    fetchApi("/_/logoff", { state: helloReq.state }).then(function() {
      window.location.href = target;
    });
  }
  itemOther.addEventListener("click", activateOther);
  onKeyActivate(itemOther, activateOther);
})();
