export function formatShareCopyText(shareUrl: string, passcode?: string): string {
  const url = (shareUrl || '').trim();
  const code = (passcode || '').trim();
  if (!code) return url;
  return `${url} 提取码: ${code}`;
}

/**
 * 复制文本到剪贴板（兼容现代 Clipboard API 与局域网 HTTP 手机浏览器无阻塞回退）
 */
export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) return false;

  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 继续尝试 DOM 回退方案
    }
  }

  try {
    const el = document.createElement('textarea');
    el.value = text;
    el.setAttribute('readonly', 'readonly');
    el.className = 'text-base';
    el.style.position = 'fixed';
    el.style.top = '-9999px';
    el.style.left = '-9999px';
    el.style.fontSize = '16px';
    el.style.opacity = '0';
    document.body.appendChild(el);
    el.select();
    el.setSelectionRange(0, text.length);
    const ok = typeof document.execCommand === 'function' ? document.execCommand('copy') : false;
    document.body.removeChild(el);
    return ok;
  } catch {
    return false;
  }
}
