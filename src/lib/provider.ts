/**
 * A web address a subscription's provider gives, as its site or its support, the way Poros opens it; '' for one the
 * shell refuses to open (src-tauri/src/weblink.rs): http or https, a host of letters, digits, dots, hyphens, a port
 * or an IPv6 address in brackets, no name or password before the host, no spaces.
 */
export function webLink(url: string): string {
  const text = url.trim()
  if (!text || text.length > 2048 || /[\s\p{Cc}]/u.test(text)) return ''
  const host = /^https?:\/\/([^/?#]*)/i.exec(text)?.[1] ?? ''
  return /^[\p{L}\p{N}.\-:[\]]+$/u.test(host) ? text : ''
}
