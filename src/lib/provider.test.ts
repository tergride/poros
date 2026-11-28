import { describe, expect, it } from 'vitest'

import { webLink } from './provider'

describe('webLink', () => {
  it('takes the http and https addresses the shell opens', () => {
    for (const url of [
      'https://provider.example.com/account',
      'http://provider.example.com',
      'HTTPS://t.me/provider_support',
      'https://[2001:db8::1]:8443/cabinet?id=1#top',
      'https://провайдер.рф/личный-кабинет',
    ]) {
      expect(webLink(url), url).toBe(url)
    }
    expect(webLink('  https://provider.example.com/  ')).toBe('https://provider.example.com/')
  })

  it('refuses what the shell refuses, so that no link is offered that does not open', () => {
    for (const url of [
      '',
      'provider.example.com',
      'file:///C:/Windows/System32/calc.exe',
      'C:\\Windows\\System32\\calc.exe',
      'tg://resolve?domain=provider',
      'javascript:alert(1)',
      'https://',
      'https:///path',
      'https://user:password@provider.example.com',
      'https://provider.example.com/a b',
      'https://provider.example.com\n/next',
      'https://provider_example.com',
      `https://example.com/${'a'.repeat(2048)}`,
    ]) {
      expect(webLink(url), url).toBe('')
    }
  })
})
