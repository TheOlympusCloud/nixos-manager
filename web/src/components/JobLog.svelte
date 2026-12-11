<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Job } from '../lib/api'
  import { jobTitle, summaryLines } from '../lib/checks'
  import { refreshJobs } from '../lib/state.svelte'
  import { report } from '../lib/ui.svelte'
  import { stripAnsi } from '../lib/util'

  let { jobId, compact = false }: { jobId: string; compact?: boolean } = $props()

  let job = $state<Job | null>(null)
  let output = $state('')
  let jobState = $state('')
  let pre = $state<HTMLElement>()
  let stick = true

  onMount(() => {
    api.job(jobId).then((j) => {
      job = j
      jobState ||= j.state
    }, report)

    // Batch chunks per animation frame; long nix builds stream a lot of small writes.
    let buf = ''
    let frame = 0
    const flush = () => {
      frame = 0
      output = buf
    }
    const es = new EventSource(api.jobEventsUrl(jobId))
    es.addEventListener('open', () => {
      buf = '' // each (re)connect replays the whole log
      flush()
    })
    es.addEventListener('output', (e) => {
      buf += stripAnsi(JSON.parse(e.data))
      frame ||= requestAnimationFrame(flush)
    })
    es.addEventListener('done', (e) => {
      es.close()
      jobState = JSON.parse(e.data).state
      api.job(jobId).then((j) => (job = j), report) // a check's summary comes with the end
      refreshJobs()
    })
    es.addEventListener('error', () => {
      if (es.readyState !== EventSource.CLOSED) return // the browser retries by itself
      api.job(jobId).then((j) => {
        job = j
        jobState = j.state
        buf = stripAnsi(j.output ?? buf)
        flush()
      }, report)
    })
    return () => {
      es.close()
      cancelAnimationFrame(frame)
    }
  })

  $effect(() => {
    void output
    if (stick && pre) pre.scrollTop = pre.scrollHeight
  })

  const kinds: Record<string, string> = { check: 'Check', lock: 'Flake lock', update: 'Input update', 'update-branch': 'Scheduled update', model: 'Evaluation', options: 'Option index', packages: 'Package index', system: 'Deployed systems' }
  const running = $derived(jobState === 'queued' || jobState === 'running' || jobState === '')
  // Evaluations and search indexes are asked for again by the views that wait on them: no button.
  const cancellable = $derived(running && !!job && ['check', 'lock', 'update', 'iso'].includes(job.kind))
  async function cancel() {
    try {
      await api.cancelJob(jobId) // the stream's done event then shows it
    } catch (e) {
      report(e, 'Cannot cancel the job')
    }
  }
</script>

{#if !compact}
  <div class="view-bar">
    <div class="title">
      <strong>{job?.commit ? `${jobTitle(job)} · ${jobId}` : `${kinds[job?.kind ?? ''] ?? 'Job'} ${jobId}`}</strong>
      <span class="state s-{jobState || 'queued'} {running ? 'badge busy' : ''}" role="status">{jobState || 'connecting'}{running ? '…' : ''}</span>
      {#if cancellable}<button class="cancel" onclick={cancel} title="Stop it: its Nix processes are killed">Cancel</button>{/if}
    </div>
    {#if job?.targets?.length}<div class="muted small">also dry-built: {job.targets.join(', ')}</div>{/if}
    {#if job?.commit}<div class="muted small">commit <span class="mono">{job.commit.slice(0, 12)}</span>, compared with the last checked commit before it</div>{/if}
    {#if job?.tree}<div class="muted small">tree <span class="mono">{job.tree.slice(0, 12)}</span></div>{/if}
  </div>
{/if}
{#if job?.summary}
  <ul class="summary" aria-label="What the check verified">
    {#each summaryLines(job.summary, !!job.commit) as line (line)}<li>{line}</li>{/each}
  </ul>
{/if}
{#if compact && cancellable}<div class="cancel-row"><button class="cancel" onclick={cancel} title="Stop it: its Nix processes are killed">Cancel</button></div>{/if}
<!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrollable log must be reachable by keyboard) -->
<pre
  class="log"
  bind:this={pre}
  tabindex="0"
  aria-label="Job output"
  onscroll={() => pre && (stick = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40)}>{output || (running ? 'Waiting for output…' : '(no output)')}</pre>

<style>
  .title {
    display: flex;
    align-items: baseline;
    gap: 2ch;
  }
  .state {
    white-space: nowrap;
  }
  .s-passed {
    color: var(--green);
  }
  .s-passed::before {
    content: '● ';
  }
  .s-failed {
    color: var(--red);
  }
  .s-failed::before {
    content: '✖ ';
  }
  .s-cancelled {
    color: var(--fg-muted);
  }
  .s-cancelled::before {
    content: '○ ';
  }
  .cancel-row {
    display: flex;
    flex: none;
    justify-content: flex-end;
  }
  .summary {
    flex: none;
    padding: var(--lh) 1ch 0;
  }
  .summary li::before {
    color: var(--accent);
    content: '‣ ';
  }
  .log {
    flex: 1;
    min-height: 0;
    padding: var(--lh) 1ch 0;
    overflow: auto;
    color: var(--fg-muted);
    white-space: pre-wrap;
    word-break: break-word;
  }
  /* Focus is a fill, not reverse video: a whole log in accent would be unreadable. */
  .log:focus-visible {
    color: var(--fg);
    background: var(--bg-hover);
  }
</style>
