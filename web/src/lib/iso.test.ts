import { describe, expect, it } from 'vitest'
import type { Checks, ISO } from './api'
import { REPORT_MODULE, flashCommand, isoBuilding, isoState, reportReadiness } from './iso'
import { host } from './testmodel'

const iso = (state: ISO['state']): ISO => ({ id: 'pc-abcdef0-1', host: 'pc', commit: 'abcdef0123', branch: 'main', state, started: '2026-11-24T08:00:00Z' })

describe('installer ISOs', () => {
  it('writes the file to a stick the person names', () => {
    expect(flashCommand('nixos-pc-abcdef0.iso')).toBe('sudo dd if=nixos-pc-abcdef0.iso of=/dev/sdX bs=4M status=progress conv=fsync')
  })
  it('knows when a build is under way', () => {
    expect(isoBuilding([iso('ready'), iso('failed')])).toBe(false)
    expect(isoBuilding([iso('ready'), iso('queued')])).toBe(true)
    expect(isoBuilding([iso('running')])).toBe(true)
  })
  it('names every state with a glyph and a word', () => {
    expect((['queued', 'running', 'failed', 'cancelled', 'ready'] as const).map((s) => isoState(iso(s)))).toEqual([
      { dot: 'busy', text: 'Waiting' },
      { dot: 'busy', text: 'Building' },
      { dot: 'err', text: 'Failed' },
      { dot: 'err', text: 'Cancelled' },
      { dot: 'ok', text: 'Ready' },
    ])
  })
  it('says whether the machine will report to Deployments once installed', () => {
    const checks = (c: Partial<Checks>): Checks => ({ ssh: true, sshPasswordAuthentication: false, sshUserKeys: 1, sshPermitRootLogin: null, fail2ban: true, autoGC: true, autoOptimise: true, zram: true, ...c })
    const pc = (c: Partial<Checks>) => reportReadiness(host('pc', { checks: checks(c) }))
    expect(pc({ comin: true, reportModule: REPORT_MODULE, reportUrl: 'http://manager:8080' })).toBeNull()
    expect(pc({ comin: true, reportModule: 0, reportUrl: '' })?.fix).toBe(true)
    expect(pc({ comin: true, reportModule: 1, reportUrl: 'http://manager:8080' })).toEqual({ fix: true, text: 'pc loads an older report module: a failed build or evaluation would not say why.' })
    expect(pc({ comin: true, reportModule: REPORT_MODULE, reportUrl: '' })).toEqual({ fix: true, text: 'fleet.deployReport.url is not set on pc, so it would report nowhere.' })
    expect(pc({ comin: false })?.text).toBe('comin does not deploy pc, so it will not report to Deployments.')
    expect(reportReadiness(host('pc', { error: 'boom', checks: checks({ comin: true }) }))).toBeNull()
    expect(reportReadiness(undefined)).toBeNull()
  })
})
