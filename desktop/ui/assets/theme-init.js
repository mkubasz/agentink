if (window.agentInkNative) {
  document.documentElement.dataset.shell = window.agentInkNative === true ? 'tauri' : window.agentInkNative;
}

try {
  const saved = localStorage.getItem('agentink-color-scheme');
  if (saved === 'light' || saved === 'dark') {
    const meta = document.querySelector('meta[name="color-scheme"]');
    if (meta) meta.content = saved;
    document.documentElement.dataset.theme = saved;
  }
} catch {
  // Keep default light scheme when storage is unavailable.
}
