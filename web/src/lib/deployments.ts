// Deployments as comin reports them: wording, the rollout picture and the setup commands.
import type { Commit, DeployOverview, DeployProgress, DeployReport, DeployState, MachineDeployment, ReportModuleUpdate } from './api'
import { ago } from './util'

export const short = (sha?: string) => (sha ?? '').slice(0, 7)

/** What a failed report failed at: comin evaluates, builds, then switches. */
export const failedStep = (phase?: string) => (phase === 'eval' ? 'Evaluation' : phase === 'build' ? 'Build' : 'Switch')

export const stateTone: Record<DeployState, 'ok' | 'warn' | 'err' | 'off'> = {
  current: 'ok',
  behind: 'warn',
  stalled: 'warn',
  failed: 'err',
  unknown: 'off',
  never: 'off',
}

/** The tile a machine counts in: silence hides what it runs now, unless it failed. */
export function tileOf(m: MachineDeployment): 'current' | 'behind' | 'failed' | 'silent' {
  if (m.state === 'failed') return 'failed'
  if (m.silent || m.state === 'unknown' || m.state === 'never') return 'silent'
  return m.state === 'stalled' ? 'behind' : m.state
}

/** Failures first, then the machines that went quiet, then those that need a look, then the rest. */
export function sortRank(m: MachineDeployment): number {
  if (m.state === 'failed') return 0
  if (m.silent) return 1
  return { stalled: 2, behind: 3, unknown: 4, never: 5, current: 6 }[m.state]
}

/** Why a silent machine is flagged, for titles and the machine page. */
export function silenceDetail(m: MachineDeployment, now = Date.now()): string {
  const since = ago(m.lastSeen, now).replace(/ ago$/, '')
  return `No report for ${since}, more than the ${m.silentAfter} hours it may stay silent: it may be off, comin or its report timer may have stopped, or it cannot reach this console.`
}

const stepName: Record<DeployProgress['step'], string> = { eval: 'Evaluating', build: 'Building', deploy: 'Switching' }

export function stateLabel(m: MachineDeployment): string {
  if (m.progress) return `${stepName[m.progress.step]}, ${m.progress.percent}%`
  switch (m.state) {
    case 'current':
      return 'Up to date'
    case 'behind':
      return `Pending, ${m.behind} behind`
    case 'stalled':
      return `Stalled, ${m.behind} behind`
    case 'failed':
      return m.failure?.phase === 'eval' ? 'Evaluation failed' : m.failure?.phase === 'build' ? 'Build failed' : 'Deploy failed'
    case 'unknown':
      return 'Unknown commit'
    case 'never':
      return m.lastSeen ? 'No deployment yet' : 'Not reporting'
  }
}

/** One sentence on what the state means, for titles and the machine page. */
export function stateDetail(m: MachineDeployment): string {
  const c = (n: number) => `${n} commit${n === 1 ? '' : 's'}`
  switch (m.state) {
    case 'current':
      return `Runs the last commit of ${m.branch}.`
    case 'behind':
      return `${c(m.behind)} behind ${m.branch}; comin should pick ${m.behind === 1 ? 'it' : 'them'} up within minutes, or once the machine is back on, and builds before it switches.`
    case 'stalled':
      return `Sends heartbeats, but has reported nothing about ${short(m.target)}, the last commit of ${m.branch}, for over ${m.stalledAfter} hours: comin may have dropped it. Restart comin there (systemctl restart comin), or push a new commit.`
    case 'failed':
      return `comin could not ${failVerb(m.failure?.phase)} ${short(m.failure?.commit)}.`
    case 'unknown':
      return `Runs ${short(m.commit)}, which is not on ${m.branch} in this working copy: pull, or it ran a branch that is gone.`
    case 'never':
      return m.lastSeen
        ? 'Sends heartbeats but has not reported a deployment yet: comin reports the next one.'
        : 'Has not reported a deployment: its report token or the address is missing there.'
  }
}

export type Rollout = {
  /** The newest commits of the branch, newest first, with the machines that run each. */
  rows: { commit: Commit; machines: MachineDeployment[] }[]
  /** Machines that follow another branch: their testing branch, or another main branch. */
  testing: MachineDeployment[]
  /** Machines on a commit older than the rows, or none that is known. */
  older: MachineDeployment[]
  /** Machines that never reported. */
  waiting: MachineDeployment[]
}

export function rollout(ov: DeployOverview): Rollout {
  const onBranch = ov.machines.filter((m) => m.branch === ov.branch && m.state !== 'never')
  const rows = ov.commits.map((commit) => ({ commit, machines: onBranch.filter((m) => m.commit === commit.sha) }))
  const placed = new Set(rows.flatMap((r) => r.machines))
  return {
    rows,
    testing: ov.machines.filter((m) => m.branch !== ov.branch && m.state !== 'never'),
    older: onBranch.filter((m) => !placed.has(m)),
    waiting: ov.machines.filter((m) => m.state === 'never'),
  }
}

/** How many reporting machines on the branch run its last commit. */
export function progress(ov: DeployOverview): { tip?: Commit; done: number; total: number } {
  const tip = ov.commits[0]
  const on = ov.machines.filter((m) => m.branch === ov.branch && m.state !== 'never')
  return { tip, done: tip ? on.filter((m) => m.commit === tip.sha).length : 0, total: on.length }
}

/** What a machine under way does now. */
export function stepText(p: DeployProgress): string {
  if (p.step === 'eval') return 'Evaluating the configuration'
  if (p.step === 'deploy') return 'Switching to the new system'
  const of = (n: number, all: number) => `${Math.min(n, all)} of ${all}`
  const what = [p.toBuild ? `building ${of(p.built, p.toBuild)}` : '', p.toFetch ? `downloading ${of(p.fetched, p.toFetch)}` : ''].filter(Boolean).join(', ')
  if (!what) return 'Preparing the build'
  return what[0].toUpperCase() + what.slice(1) + (p.item ? ` · ${p.item}` : '')
}

/** A deployment under way in one line: its commit, what the machine does now, and since when. */
export const progressText = (p: DeployProgress, now = Date.now()) => `${short(p.commit)} · ${stepText(p)} · started ${ago(p.started, now)}`

const lately = (at: string | undefined, now: number) => !!at && now - Date.parse(at) < 3600_000
/** It lags a commit its branch got less than an hour ago. */
const catchingUp = (m: MachineDeployment, now: number) => m.state === 'behind' && lately(m.behindSince, now)

export type SlideRow = { m: MachineDeployment; state: 'running' | 'waiting' | 'failed' | 'done'; percent: number; label: string; detail: string }

/** The machines of a rollout while one of them still deploys, or is about to: the nearest to its end first. Else none. */
export function deploySlide(ov: DeployOverview | null, now = Date.now()): SlideRow[] {
  const rows = (ov?.machines ?? []).flatMap((m): SlideRow[] => {
    const p = m.progress
    if (p) return [{ m, state: 'running', percent: p.percent, label: `${100 - p.percent}% left`, detail: progressText(p, now) }]
    if (catchingUp(m, now) && !m.silent)
      return m.sendsProgress
        ? [{ m, state: 'waiting', percent: 0, label: 'Waiting', detail: 'comin picks the commit up within a minute or so' }]
        : [{ m, state: 'waiting', percent: 0, label: 'No live progress', detail: 'its report module is older: update it from Health to see how far it is' }]
    if (m.failure && m.failure.commit === m.target && lately(m.failure.at, now)) return [{ m, state: 'failed', percent: 0, label: stateLabel(m), detail: stateDetail(m) }]
    if (m.state === 'current' && lately(m.deployedAt, now)) return [{ m, state: 'done', percent: 100, label: 'Done', detail: stateDetail(m) }]
    return []
  })
  if (!rows.some((r) => r.state === 'running' || r.state === 'waiting')) return []
  const rank = { running: 0, waiting: 1, failed: 2, done: 3 }
  return rows.sort((a, b) => rank[a.state] - rank[b.state] || b.percent - a.percent || a.m.host.localeCompare(b.m.host))
}

/** Puts the newest progress in the overview; true when a deployment started, moved to another commit or ended, which changes more than that. */
export function mergeProgress(ov: DeployOverview, now: Record<string, DeployProgress>): boolean {
  let changed = false
  for (const m of ov.machines) {
    if (m.progress?.commit !== now[m.host]?.commit) changed = true
    m.progress = now[m.host]
  }
  return changed
}

/** Something is catching up: a machine lags a commit made less than an hour ago. */
export function rollingOut(ov: DeployOverview | null, now = Date.now()): boolean {
  return !!ov?.machines.some((m) => catchingUp(m, now))
}

/** Poll every 5 s while a rollout runs, every 15 s while machines lag, else every minute. */
export function pollInterval(ov: DeployOverview | null, now = Date.now()): number {
  if (rollingOut(ov, now)) return 5_000
  return ov?.machines.some((m) => m.state === 'behind') ? 15_000 : 60_000
}

/** The question before forgetting a machine's reports. */
export function forgetQuestion(m: MachineDeployment): string {
  const n = m.reports.length
  return `Delete ${n === 1 ? 'the deployment report' : `the ${n} deployment reports`} of ${m.host}? If it still runs comin and reports again, it comes back.`
}

/** What Update the report module did, and what is left. */
export function reportUpdateText(u: ReportModuleUpdate): string {
  const and = (xs: string[]) => (xs.length > 1 ? `${xs.slice(0, -1).join(', ')} and ${xs.at(-1)}` : xs[0])
  const one = (xs: string[], a: string, b: string) => (xs.length === 1 ? a : b)
  const changed = u.files.length + u.machines.length + u.addressed.length > 0
  return [
    u.files.length ? `Wrote ${and(u.files)}.` : 'The report module was already this release’s.',
    u.machines.length ? `${and(u.machines)} ${one(u.machines, 'loads', 'load')} it now, from a custom.nix next to ${one(u.machines, 'its', 'their')} managed.json.` : '',
    u.addressed.length ? `${and(u.addressed)} ${one(u.addressed, 'reports', 'report')} to ${u.url} now, set in ${one(u.addressed, 'its', 'their')} managed.json.` : '',
    u.url ? '' : 'No machine reports yet and this page’s address is not one the machines reach: set fleet.deployReport.url as Deployments → Setup shows.',
    u.byHand.length ? `${and(u.byHand)} ${one(u.byHand, 'needs', 'need')} a file of yours changed: an import of modules/report-deployments.nix, or fleet.deployReport.url.` : '',
    u.notEvaluated.length ? `${and(u.notEvaluated)} did not evaluate: update again once ${one(u.notEvaluated, 'it does', 'they do')}.` : '',
    changed ? 'Commit and push it: comin deploys it on every machine.' : '',
  ]
    .filter(Boolean)
    .join(' ')
}

/** What one report says, for a machine's recent reports. */
export function reportText(r: DeployReport): string {
  if (r.status === 'superseded') return `${r.phase === 'build' ? 'build' : 'deploy'} cancelled for a newer commit`
  if (r.phase === 'eval') return 'evaluation failed'
  if (r.phase === 'build') return `build ${r.status}`
  return r.status === 'done' ? 'deployed' : 'deploy failed'
}

/** The first lines of an error, or those around what failed when more comes before it, for cards and table cells. */
export function excerpt(error: string | undefined, lines = 4, chars = 360): string {
  const all = (error ?? '').trim().split('\n')
  const cause = all.findIndex((l) => /^\s*error:|units failed:|^Activation script snippet /.test(l))
  const from = cause < lines ? 0 : cause - Math.floor(lines / 2)
  const text = all.slice(from, from + lines).join('\n')
  return text.length > chars ? text.slice(0, chars).trimEnd() + '…' : text
}

export const driftLabel = { manual: 'Changed by hand', restart: 'After a restart', unfinished: 'Switch unfinished' }

/** How what a machine runs differs from what its deployed commit builds, or "". */
export function driftDetail(m: MachineDeployment): string {
  switch (m.drift) {
    case 'manual':
      return `Runs a system that no deployment made: not what ${short(m.commit)} builds, and not what it boots into from comin. Someone ran nixos-rebuild there, or rolled back; the next commit that changes it replaces it.`
    case 'unfinished':
      return `Did not finish switching: what runs is not what ${short(m.commit)} builds, but comin got it there. A switch failed partway: journalctl -u comin says why.`
    case 'restart':
      return `${short(m.commit)} is installed and runs from the next start of the machine: comin only installs there (operation = "boot"), or another boot entry was picked.`
    default:
      return ''
  }
}

/** The machines whose last report used the shared fleet token, while it is accepted. */
export const onSharedToken = (ov: DeployOverview | null): string[] =>
  ov?.sharedToken ? ov.machines.filter((m) => m.sharedToken).map((m) => m.host).sort() : []

export const TOKEN_FILE = '/var/lib/nixos-manager-report/token'

/** The line that turns reporting on, for modules/common.nix. */
export const urlLine = (url: string) => `fleet.deployReport.url = "${url}";`

/** Puts the token on a machine over SSH. It travels on stdin, so it is in no command line on either side. */
export const installCommand = (token: string, host: string) => `echo '${token}' | ssh root@${host} 'install -D -m 600 /dev/stdin ${TOKEN_FILE}'`

/** Addresses only this computer can reach: the machines need the manager's LAN or Tailscale address. */
export const localOnly = (hostname: string) => ['localhost', '127.0.0.1', '[::1]', '::1'].includes(hostname)

/** The machine a branch tries changes on: the one whose testing branch it is. */
export function trialOf(ov: DeployOverview | null, branch: string): MachineDeployment | undefined {
  return branch ? ov?.machines.find((m) => m.testing === branch) : undefined
}

/** The machines a change checked on branch can be tried on: those the check built whose comin follows branch, with a testing branch. */
export function tryTargets(ov: DeployOverview | null, branch: string, built: string[]): MachineDeployment[] {
  return (ov?.machines ?? []).filter((m) => built.includes(m.host) && m.main === branch && !!m.testing)
}

export type Rollback = { label: string; question: string; list: string; message: string; rev: string; since: string }

/** Rolling a failed machine back: reverting the commits since the one it runs (one change), with the words for it. */
/** The verb for what failed: comin could not … the commit. */
const failVerb = (phase?: string) => (phase === 'eval' ? 'evaluate' : phase === 'build' ? 'build' : 'switch to')

/** light: light mode, where the revert is not checked here before it is committed. */
export function rollbackOf(m: MachineDeployment, light = false): Rollback | null {
  const cs = m.culprits ?? []
  if (!cs.length || !m.commit || !m.failure) return null
  const [newest] = cs
  const did = failVerb(m.failure.phase)
  const checks = light ? '' : ' runs the checks, and'
  const base = { rev: newest.sha, since: m.commit }
  if (cs.length === 1)
    return {
      ...base,
      label: `Revert the commit that broke ${m.host}`,
      question: `${m.host} failed to ${did} ${short(newest.sha)} “${newest.subject}”, the only commit since ${short(m.commit)}, which it runs. This stages the opposite of that commit,${checks} then you commit and push it: every machine it changed gets the revert.`,
      list: '',
      message: `Revert "${newest.subject}"\n\nThis reverts commit ${newest.sha}.`,
    }
  return {
    ...base,
    label: `Revert the ${cs.length} commits since ${m.host} last deployed`,
    question: `${m.host} failed to ${did} ${short(newest.sha)} after ${cs.length} commits since ${short(m.commit)}, which it runs. Any of them may have broken it, so this stages the opposite of all ${cs.length} as one change,${checks} then you commit and push it. To keep some, revert only the one at fault from History instead.`,
    list: cs.map((c) => `${short(c.sha)} ${c.subject}`).join('\n'),
    message: `Revert the ${cs.length} commits that broke ${m.host}\n\nThis reverts commits ${cs.map((c) => c.sha).join(', ')}.`,
  }
}
