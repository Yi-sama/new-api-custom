(() => {
  "use strict";
  const button = document.getElementById("login");
  const message = document.getElementById("message");
  const cookie = (name) => {
    const part = document.cookie.split("; ").find((item) => item.startsWith(name + "="));
    return part ? decodeURIComponent(part.substring(name.length + 1)) : "";
  };
  const query = new URLSearchParams(location.search);
  const request = query.get("request");
  const code = query.get("code");
  if (location.search) history.replaceState(null, "", "/wallet/login");
  async function submit(route, body) {
    button.disabled = true;
    message.classList.remove("error");
    message.textContent = route === "complete" ? "正在登录..." : "正在前往 NewAPI...";
    try {
      const auth = cookie("Authorization");
      const response = await fetch("/wallet/api/login/" + route, {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: {
          "Content-Type": "application/json", "X-Wallet-CSRF": cookie("__Host-wallet-csrf"),
          ...(auth ? { Authorization: auth } : {})
        },
        body: JSON.stringify(body)
      });
      const result = await response.json();
      if (!response.ok || !result.success) throw new Error(result.message || "登录未完成，请重试。");
      location.assign(route === "complete" ? result.data.redirect : result.data.authorize_url);
    } catch (error) {
      message.textContent = error instanceof TypeError ? "网络请求失败，请重新发起登录。" : error.message;
      message.classList.add("error");
      button.disabled = false;
    }
  }
  button.onclick = () => submit("start", {});
  if (request && code) submit("complete", { request, code });
})();
