import { describe, expect, it } from 'vitest'
import type { SelfUpdateStatus } from './api'
import { notice, underWay } from './selfupdate'

const st = (s: Partial<SelfUpdateStatus> = {}): SelfUpdateStatus => ({ version: '5345632', behind: 0, installs: true, ...s })
const run = (state: string, log = '') => ({ run: { state, log } })

describe('the update of nixos-manager itself', () => {
  it('says nothing while up to date, before the first answer, or when GitHub could not tell', () => {
    expect(notice(null, '')).toBeNull()
    expect(notice(st(), '5345632')).toBeNull()
    expect(notice(st(run('done')), '5345632')).toBeNull()
    expect(notice(st({ error: 'cannot reach GitHub' }), '5345632')).toBeNull()
  })

  it('offers a new version with a button where the host installs it, else tells how', () => {
    expect(notice(st({ behind: 1 }), '5345632')).toMatchObject({ tone: 'accent', action: 'update', text: 'A new version of nixos-manager is available: 1 commit since 5345632.' })
    expect(notice(st({ behind: 3, installs: false }), '5345632')).toMatchObject({ action: 'howto', text: expect.stringContaining('3 commits') })
    expect(notice(st({ behind: 1, ...run('done') }), '5345632')?.action).toBe('update') // main moved on since the last update
  })

  it('follows an update to its end, even after the new version took over', () => {
    for (const state of ['requested', 'fetching', 'building', 'checking', 'reverting']) {
      const s = st({ version: 'abcdef0', behind: 1, ...run(state) })
      expect(underWay(s)).toBe(true)
      expect(notice(s, '5345632')).toEqual({ tone: 'busy', text: expect.stringMatching(/^Updating nixos-manager: /) }) // no button, and no reload until the host is content with it
    }
    const done = st({ version: 'abcdef0', ...run('done') })
    expect(underWay(done)).toBe(false)
    expect(notice(done, '5345632')).toMatchObject({ action: 'reload', text: expect.stringContaining('abcdef0') })
  })

  it('says that an update failed until this server is up to date some other way', () => {
    expect(notice(st({ behind: 2, ...run('failed', 'error: x') }), '5345632')).toMatchObject({ tone: 'err', action: 'update', text: expect.stringContaining('still runs 5345632') })
    expect(notice(st({ error: 'cannot reach GitHub', ...run('failed') }), '5345632')).toMatchObject({ tone: 'err', action: 'update' })
    expect(notice(st({ behind: 0, ...run('failed') }), '5345632')).toBeNull()
  })
})
