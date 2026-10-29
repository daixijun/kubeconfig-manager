import { Clipboard } from "@wailsio/runtime";

// Wails bindings reject promise with an Error carrying the Go error message.
export function errText(e: unknown): string {
  if (e instanceof Error) {
    return e.message;
  }
  return String(e);
}

// 写入系统剪贴板：优先用 Wails 原生剪贴板（不依赖浏览器安全上下文），
// 在纯浏览器调试环境下回退到 Web API。
export async function copyText(text: string): Promise<void> {
  try {
    await Clipboard.SetText(text);
    return;
  } catch {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return;
    }
    throw new Error("当前环境不支持写入剪贴板");
  }
}
