// The update of nixos-manager itself, kept fresh while the console is open.
import { api, type SelfUpdateStatus } from './api'
import { outOfDate } from './selfupdate'
import { app, fileTabs } from './state.svelte'
import { report } from './ui.svelte'

export const selfUpdate = $state({
  status: null as SelfUpdateStatus | null,
  loaded: '', // the server's version when this page loaded
})

function show(s: SelfUpdateStatus) {
  selfUpdate.status = s
  selfUpdate.loaded ||= s.version
  // This page came from the version before. Unsaved files keep it; the banner offers the reload.
  if (outOfDate(s, selfUpdate.loaded) && !fileTabs().some((t) => t.dirty)) location.reload()
}

/** refresh: ask GitHub now, not only when the server's last answer is old. */
export const loadSelfUpdate = async (refresh = false) => show(await api.selfUpdate(refresh))

/** Asks now and then every ms; returns the stop function (for $effect). */
export function pollSelfUpdate(ms: number): () => void {
  const ask = () => {
    if (!app.needLogin) loadSelfUpdate().catch(() => {}) // the server restarts in an update: the next one tells
  }
  ask()
  const id = setInterval(ask, ms)
  return () => clearInterval(id)
}

export async function startSelfUpdate() {
  try {
    show(await api.startSelfUpdate())
  } catch (e) {
    report(e, 'Cannot update nixos-manager')
  }
}
