// Installer ISOs (Machines → Installer ISO): what the list and the install steps say.
import type { Host, ISO } from './api'

/** fleet.deployReport.version of this release's modules/report-deployments.nix (reportModuleVersion on the server). */
export const REPORT_MODULE = 2

/**
 * Whether the machine, installed from its ISO, will report to Deployments, from the working copy's evaluation: null when it
 * will (or is not known), else why not; fix when Update the report module mends it.
 */
export function reportReadiness(h: Host | undefined): { fix: boolean; text: string } | null {
  const c = h?.checks
  if (!h || !c || h.error) return null
  if (!c.comin) return { fix: false, text: `comin does not deploy ${h.name}, so it will not report to Deployments.` }
  if (!c.reportModule) return { fix: true, text: `${h.name} does not load the deployment report module: it would never tell Deployments what it runs.` }
  if (c.reportModule < REPORT_MODULE) return { fix: true, text: `${h.name} loads an older report module: a failed build or evaluation would not say why.` }
  if (!c.reportUrl) return { fix: true, text: `fleet.deployReport.url is not set on ${h.name}, so it would report nowhere.` }
  return null
}

/** The command that writes an ISO to a USB stick: /dev/sdX is the stick, which it erases. */
export const flashCommand = (file: string) => `sudo dd if=${file} of=/dev/sdX bs=4M status=progress conv=fsync`

/** Whether a build is waiting or running. */
export const isoBuilding = (isos: ISO[]) => isos.some((i) => i.state === 'queued' || i.state === 'running')

/** A build's state as a status dot and a word. */
export function isoState(i: ISO): { dot: 'busy' | 'err' | 'ok'; text: string } {
  switch (i.state) {
    case 'queued':
      return { dot: 'busy', text: 'Waiting' }
    case 'running':
      return { dot: 'busy', text: 'Building' }
    case 'failed':
      return { dot: 'err', text: 'Failed' }
    case 'cancelled':
      return { dot: 'err', text: 'Cancelled' }
    default:
      return { dot: 'ok', text: 'Ready' }
  }
}
