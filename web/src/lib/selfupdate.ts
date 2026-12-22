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
  reverting: 'that did not work, so going back to the version before…',
}

export const underWay = (s: SelfUpdateStatus | null) => !!s?.run && s.run.state !== 'done' && s.run.state !== 'failed'

/** loaded: the server's version when this page loaded. */
export function notice(s: SelfUpdateStatus | null, loaded: string): Notice | null {
  if (!s) return null
  if (s.run && underWay(s)) return { tone: 'busy', text: `Updating nixos-manager: ${steps[s.run.state] ?? s.run.state}` }
  // Only offered: this page cannot know what is typed in all of its forms and would be lost.
  if (s.version !== loaded) return { tone: 'accent', text: `nixos-manager was updated to ${s.version}. Reload this page to use it.`, action: 'reload' }
  const action = s.installs ? 'update' : 'howto'
  // Also while GitHub cannot be asked, which may be why it failed.
  if (s.run?.state === 'failed' && (s.behind || s.error)) return { tone: 'err', text: `The update of nixos-manager failed: this server still runs ${s.version}.`, action }
  if (!s.behind) return null
  return { tone: 'accent', text: `A new version of nixos-manager is available: ${plural(s.behind, 'commit')} since ${s.version}.`, action }
}
