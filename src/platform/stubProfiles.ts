import type { CoreError } from './core'
import type { LinkInfo, PresetCopy, PresetRule, Server, ServerCheck, ServerForms } from './core-types'
import {
  CoreSingBox,
  CoreXray,
  LinkPreset,
  LinkServer,
  LinkSubscription,
  ReasonInvalidLink,
  ReasonInvalidURL,
  ReasonSecretsLost,
  ReasonSingleServer,
} from './core-types'
import type { Profile } from './profile-types'
import { ProblemChainShort, ProblemF5SAML, ProblemMissing, ProblemUnknownType, ProblemXrayMuxEmpty } from './profile-types'
import { partKey } from './stubEndpoints'
import stubForms from './stubForms.json'
import { checkRoutingInput, compactRoutingJSON } from './stubRoutingFiles'
import { failed } from './stubRpc'

const presetLinkPrefix = 'poros://route/'

/** What a link or a file of a preset holds, as the engine writes it: what is unset left out, as undefined. */
export function presetJSON(copy: PresetCopy) {
  return {
    kind: 'poros-preset',
    v: 1,
    based_on: copy.basedOn || undefined,
    name: copy.name,
    advanced: copy.advanced || undefined,
    rules: copy.rules.map((rule) => ({ name: rule.name || undefined, conditions: rule.conditions, invert: rule.invert || undefined, off: rule.off || undefined, action: rule.action })),
    dns: copy.dns || undefined,
    direct_dns: copy.directDns || undefined,
    default: copy.default || undefined,
  }
}

/**
 * The link not compressed, unlike the engine's: the compression streams of a browser are asynchronous, and a link of
 * plain JSON reads in the engine too.
 */
export function encodeLink(copy: PresetCopy): string {
  return presetLinkPrefix + encodeBase64(compactRoutingJSON(presetJSON(copy)))
}

export function encodeBase64(data: string): string {
  const bytes = new TextEncoder().encode(data)
  let binary = ''
  // A single spread can exceed the browser's argument limit for large profiles.
  const chunk = 8192
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  const base64 = btoa(binary)
  return base64.replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
}

/** A link, or the text of a preset file, which is its JSON. */
export function decodeLink(link: string): PresetCopy {
  const text = link.trim()
  const file = text.startsWith('{')
  if (!file && !text.toLowerCase().startsWith(presetLinkPrefix)) {
    throw failed(ReasonInvalidLink, `a preset link starts with ${presetLinkPrefix}`)
  }
  try {
    const base64 = text.slice(presetLinkPrefix.length).replaceAll('-', '+').replaceAll('_', '/')
    const json = file ? text : new TextDecoder().decode(Uint8Array.from(atob(base64), (c) => c.charCodeAt(0)))
    checkRoutingInput(json)
    const data = JSON.parse(json) as Record<string, unknown>
    const known = ['kind', 'v', 'based_on', 'name', 'advanced', 'rules', 'dns', 'direct_dns', 'default']
    if (data.kind !== 'poros-preset' || data.v !== 1 || Object.keys(data).some((key) => !known.includes(key))) throw new Error()
    return {
      id: '',
      builtin: false,
      basedOn: String(data.based_on ?? ''),
      name: String(data.name ?? ''),
      advanced: data.advanced === true,
      rules: ((data.rules as Partial<PresetRule>[] | undefined) ?? []).map((rule) => ({ name: '', invert: false, off: false, ...rule }) as PresetRule),
      dns: String(data.dns ?? ''),
      directDns: String(data.direct_dns ?? ''),
      default: String(data.default ?? ''),
      inherited: [],
    }
  } catch {
    throw failed(ReasonInvalidLink, 'the link holds no Poros preset')
  }
}

function decodeBase64(data: string): string {
  const bytes = Uint8Array.from(atob(data.replaceAll('-', '+').replaceAll('_', '/')), (c) => c.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

/** A poros://add/ link holds the profile as JSON in base64url; null for anything else. */
function readPorosLink(data: string): Profile | null {
  try {
    const profile = JSON.parse(decodeBase64(data.trim())) as Profile
    return validProfile(profile) ? profile : null
  } catch {
    return null
  }
}

// The profiles Poros makes up have no address of their own.
const compoundTypes = ['chain', 'custom', 'direct']

/** Enough of profile.Validate for the screens: a type with its part, an address and a port. */
function validProfile(p: Profile): boolean {
  const part = (p as unknown as Record<string, unknown>)[partKey(p.type)]
  if (typeof part !== 'object' || part === null) return false
  return compoundTypes.includes(p.type) || (!!p.server?.trim() && p.server_port >= 1 && p.server_port <= 65535)
}

/** The forms of core/profile/fields.go, which TestStubForms in core/engine keeps the same. */
export const forms = stubForms as ServerForms

/** The rules of servers.check as far as screens need them. */
export function checkProfile(p: Profile): ServerCheck {
  const vless = p.vless
  const verification = vless?.tls?.use_system_ca || vless?.tls?.reality?.mldsa65_verify || vless?.tls?.verify_peer_cert_by_name?.length
  const mux = vless?.xray_multiplex
  const xray = mux?.enabled || vless?.flow === 'xtls-rprx-vision-udp443' || verification || vless?.encryption || vless?.transport?.type === 'xhttp'
  const core = xray ? CoreXray : CoreSingBox
  if (!forms.forms.some((f) => f.type === p.type)) {
    return { core, problem: { reason: ProblemUnknownType, value: p.type, text: `unknown server type "${p.type}"` }, link: '' }
  }
  if (!validProfile(p)) return { core, problem: { reason: ProblemMissing, field: 'server', text: 'the server address is missing' }, link: '' }
  if (mux?.enabled && !mux.max_inner_conns && !mux.xudp_max_inner_conns) {
    return { core, problem: { reason: ProblemXrayMuxEmpty, field: 'xrayMux.enabled', text: 'enable at least one TCP or XUDP pool' }, link: '' }
  }
  if (p.openconnect?.saml && (p.openconnect.flavor !== 'f5' || p.openconnect.insecure)) {
    return { core, problem: { reason: ProblemF5SAML, field: 'openconnect.saml', text: 'SAML needs F5 with certificate verification' }, link: '' }
  }
  if (p.type === 'chain' && (p.chain?.servers?.length ?? 0) < 2) {
    return { core, problem: { reason: ProblemChainShort, field: 'chain.servers', text: 'a chain needs at least two servers' }, link: '' }
  }
  const shared = Object.values(shareSchemes).includes(p.type)
  return { core, link: p.type === 'chain' ? '' : shared ? writeShareLink(p) : 'poros://add/' + encodeBase64(JSON.stringify(p)) }
}

const shareSchemes: Record<string, string> = {
  vless: 'vless',
  vmess: 'vmess',
  trojan: 'trojan',
  ss: 'shadowsocks',
  hysteria2: 'hysteria2',
  hy2: 'hysteria2',
  tuic: 'tuic',
  socks: 'socks',
  anytls: 'anytls',
  wireguard: 'wireguard',
  wg: 'wireguard',
  hysteria: 'hysteria',
  'naive+https': 'naive',
  'naive+quic': 'naive',
  ssh: 'ssh',
  snell: 'snell',
}

/** A throne://add/ link holds a sing-box outbound with the name as its tag. */
function readThroneLink(data: string): Profile | null {
  try {
    const { tag, type, server, server_port: port, ...rest } = JSON.parse(decodeBase64(data.trim())) as Record<string, unknown>
    if (!Object.values(shareSchemes).includes(type as string)) return null
    const profile = { type, name: tag ?? '', server, server_port: port, [type as string]: rest } as unknown as Profile
    return validProfile(profile) ? profile : null
  } catch {
    return null
  }
}

/** A share link the stub reads back: the scheme, the address and the name, as readShareLink needs. */
export function writeShareLink(p: Profile): string {
  const scheme = Object.keys(shareSchemes).find((key) => shareSchemes[key] === p.type)!
  const host = p.server.includes(':') ? `[${p.server}]` : p.server
  const tls = p.vless?.tls
  if (tls?.use_system_ca || p.vless?.xray_multiplex) return 'poros://add/' + encodeBase64(JSON.stringify(p))
  if (p.vless && tls && (p.vless.flow || tls.verify_peer_cert_by_name?.length || tls.reality?.mldsa65_verify)) {
    const url = new URL(`vless://${host}:${p.server_port}`)
    url.username = p.vless.uuid
    url.hash = p.name ?? ''
    url.searchParams.set('security', tls.reality?.enabled ? 'reality' : 'tls')
    if (p.vless.flow) url.searchParams.set('flow', p.vless.flow)
    if (tls.server_name) url.searchParams.set('sni', tls.server_name)
    if (tls.reality?.public_key) url.searchParams.set('pbk', tls.reality.public_key)
    if (tls.reality?.mldsa65_verify) url.searchParams.set('pqv', tls.reality.mldsa65_verify)
    if (tls.verify_peer_cert_by_name?.length) url.searchParams.set('vcn', tls.verify_peer_cert_by_name.join(','))
    return url.href
  }
  return `${scheme}://${host}:${p.server_port}` + (p.name ? '#' + encodeURIComponent(p.name) : '')
}

/** A share link read as far as the stub needs: the scheme gives the protocol, the fragment the name. */
export function readShareLink(line: string): Profile | null {
  if (line.toLowerCase().startsWith('poros://add/')) return readPorosLink(line.slice('poros://add/'.length))
  if (line.toLowerCase().startsWith('throne://add/')) return readThroneLink(line.slice('throne://add/'.length))
  try {
    const url = new URL(line)
    const type = shareSchemes[url.protocol.slice(0, -1).toLowerCase()]
    if (!type || !url.hostname || !url.port) return null
    const name = decodeURIComponent(url.hash.slice(1))
    const q = url.searchParams
    if (type === 'vless' && (q.get('pqv') || q.get('vcn') || q.get('flow'))) {
      const reality = q.get('security') === 'reality'
      return {
        type, name, server: url.hostname, server_port: Number(url.port),
        vless: {
          uuid: url.username,
          flow: q.get('flow') || undefined,
          tls: {
            enabled: true,
            server_name: q.get('sni') || undefined,
            verify_peer_cert_by_name: q.get('vcn')?.split(',').map((s) => s.trim()).filter(Boolean),
            reality: reality ? { enabled: true, public_key: q.get('pbk') || '', mldsa65_verify: q.get('pqv') || '' } : undefined,
          },
        },
      }
    }
    return { type, name, server: url.hostname, server_port: Number(url.port), [type]: {} }
  } catch {
    return null
  }
}

const regional = (c: string | undefined) => c !== undefined && c.codePointAt(0)! >= 0x1f1e6 && c.codePointAt(0)! <= 0x1f1ff

const noMeasures = { security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '' }

/** The view of a server, as serverRecord.view in core/engine/servers.go; the stub knows only SOCKS as insecure. */
export function serverOf(p: Profile, id: string, groupId: string): Server {
  const name = p.name?.trim() || (compoundTypes.includes(p.type) ? p.type : p.server + ':' + p.server_port)
  const flag = [...name].slice(0, 2)
  const country = regional(flag[0]) && regional(flag[1]) ? flag.map((c) => String.fromCharCode(c.codePointAt(0)! - 0x1f1e6 + 65)).join('') : ''
  const security = p.type === 'socks' ? 'none' : ''
  return { id, groupId, name, protocol: p.type, host: p.server, port: p.server_port, country, latency: 0, ...noMeasures, security }
}

// As core/engine/secrets.go: a secret saved on another computer stays lost while its field is empty.
export function stillLost(need: string[] | undefined, p: Profile): string[] | undefined {
  const kept = (need ?? []).filter((name) => {
    let value: unknown = p
    for (const key of name.split('.')) value = (value as Record<string, unknown> | null | undefined)?.[key]
    return value === undefined || value === null || value === ''
  })
  return kept.length > 0 ? kept : undefined
}

export function lostSecrets(server: Server): CoreError {
  return failed(ReasonSecretsLost, `${server.name} was saved on another computer, and its secrets cannot be read here`)
}

/** The rules of core/engine/links.go: nothing is added, the link is only read. */
export function parseOutsideLink(link: string): LinkInfo {
  const match = /^(poros|throne):\/\/([^/]*)\/?(.*)$/i.exec(link.trim())
  if (!match) throw failed(ReasonInvalidLink, 'not a poros:// link')
  const [, scheme = '', command = '', data = ''] = match
  switch (command.toLowerCase()) {
    case 'addsub': {
      let text = data.trim()
      if (!/^https?:\/\//i.test(text)) {
        try {
          text = decodeBase64(text).trim()
        } catch {
          throw failed(ReasonInvalidLink, 'the subscription link is damaged')
        }
      }
      const cut = text.indexOf('#')
      const url = cut < 0 ? text : text.slice(0, cut)
      let name = cut < 0 ? '' : text.slice(cut + 1)
      try {
        name = decodeURIComponent(name)
      } catch {
        // A name that is not escaped stays as it is.
      }
      if (!/^https?:\/\/[^/\s]/i.test(url)) {
        if (/^[a-z][a-z0-9+.-]*:\/\/\S/i.test(url)) {
          throw failed(ReasonSingleServer, 'this is a link to one server, not a subscription')
        }
        throw failed(ReasonInvalidURL, 'a subscription link starts with http:// or https://')
      }
      return { kind: LinkSubscription, url, name: name.trim() }
    }
    case 'add': {
      const profile = scheme.toLowerCase() === 'poros' ? readPorosLink(data) : readThroneLink(data)
      if (!profile) throw failed(ReasonInvalidLink, `the ${scheme.toLowerCase()}://add/ link is damaged`)
      return { kind: LinkServer, url: '', name: '', server: serverOf(profile, '', ''), profile }
    }
    case 'route':
      if (scheme.toLowerCase() !== 'poros') throw failed(ReasonInvalidLink, 'Throne routing profiles are not Poros presets')
      return { kind: LinkPreset, url: '', name: '', preset: decodeLink(presetLinkPrefix + data) }
  }
  throw failed(ReasonInvalidLink, 'unknown poros:// link')
}
