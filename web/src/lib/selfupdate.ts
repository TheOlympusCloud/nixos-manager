// The update of nixos-manager itself: what the banner says.
import type { SelfUpdateStatus } from './api'
import { plural } from './format'

/** action: update offers the button, howto the README (this host installs nothing by itself), reload this page. */
export type Notice = { tone: 'accent' | 'busy' | 'err'; text: string; action?: 'update' | 'howto' | 'reload' }

const steps: Record<string, string> = {
  requested: 'asking the host to start…',
  fetching: 'getting the new version…',
  building: 'building and installing it, which takes a few minutes. The console restarts at the end.',
  checking: 'checking that the new version answers…',
  reverting: 'the new version does not answer, so going back to the one before…',
}

export const underWay = (s: SelfUpdateStatus | null) => !!s?.run && s.run.state !== 'done' && s.run.state !== 'failed'

/** The server runs another version than the one this page came from, for good. */
export const outOfDate = (s: SelfUpdateStatus, loaded: string) => !underWay(s) && s.version !== loaded

/** loaded: the server's version when this page loaded. */
export function notice(s: SelfUpdateStatus | null, loaded: string): Notice | null {
  if (!s) return null
  if (s.run && underWay(s)) return { tone: 'busy', text: `Updating nixos-manager: ${steps[s.run.state] ?? s.run.state}` }
  if (outOfDate(s, loaded)) return { tone: 'accent', text: `nixos-manager was updated to ${s.version}. Reload this page to use it.`, action: 'reload' }
  if (!s.behind) return null
  const action = s.installs ? 'update' : 'howto'
  if (s.run?.state === 'failed') return { tone: 'err', text: `The update of nixos-manager failed: this server still runs ${s.version}.`, action }
  return { tone: 'accent', text: `A new version of nixos-manager is available: ${plural(s.behind, 'commit')} since ${s.version}.`, action }
}
