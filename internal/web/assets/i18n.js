// sqlo speaks English by default; I18N.zh maps English keys to concise Chinese.
// A missing key falls back to English. {name} slots are filled by t(str, vars).
const I18N = {
  zh: {
    "Add": "新建",
    "Add Connection": "新建连接",
    "Edit {id}": "编辑 {id}",
    "ID": "ID",
    "Driver": "驱动",
    "Mode": "权限",
    "Read-only": "只读",
    "Read-write": "可写",
    "Timeout (s)": "超时 (s)",
    "Max rows": "行数上限",
    "Note": "备注",
    "Optional note for AI": "给 AI 看的备注（可选）",
    "Test": "测试",
    "Testing...": "测试中...",
    "Edit": "编辑",
    "Delete": "删除",
    "Confirm?": "确认?",
    "Cancel": "取消",
    "Save": "保存",
    "MCP": "MCP",
    "MCP copied": "已复制 MCP 配置",
    "No connections": "暂无连接",
    "OK · {ms}ms · {ver}": "成功 · {ms}ms · {ver}",
    "Failed · {ms}ms · {err}": "失败 · {ms}ms · {err}",
    "Connected": "已连接",
  },
};

let currentLang = (() => {
  const saved = localStorage.getItem("sqlo_lang");
  if (saved === "zh" || saved === "en") return saved;
  return (navigator.language || "").toLowerCase().startsWith("zh") ? "zh" : "en";
})();

function t(str, vars) {
  const dict = currentLang === "en" ? null : I18N[currentLang];
  let out = (dict && dict[str]) || str;
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      out = out.replaceAll("{" + k + "}", String(v ?? ""));
    }
  }
  return out;
}

function applyI18n() {
  document.documentElement.lang = currentLang === "zh" ? "zh-CN" : "en";
  for (const el of document.querySelectorAll("[data-i18n]")) {
    el.textContent = t(el.dataset.i18n);
  }
  for (const el of document.querySelectorAll("[data-i18n-placeholder]")) {
    el.placeholder = t(el.dataset.i18nPlaceholder);
  }
  const btn = document.getElementById("btn-lang");
  if (btn) btn.textContent = currentLang === "zh" ? "EN" : "中文";
}

function setLang(lang, onDone) {
  currentLang = lang;
  localStorage.setItem("sqlo_lang", lang);
  applyI18n();
  if (onDone) onDone();
}
