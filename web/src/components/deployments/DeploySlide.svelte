<script lang="ts">
  import type { DeployOverview } from '../../lib/api'
  import { frame } from '../../lib/ascii'
  import { deploySlide, short, type SlideRow } from '../../lib/deployments'
  import { plural } from '../../lib/format'
  import { machineLink } from '../../lib/router.svelte'
  import { ago } from '../../lib/util'
  import Bar from '../cell/Bar.svelte'

  /** How far each machine of the rollout under way is, live; nothing when none deploys. */
  let { ov }: { ov: DeployOverview } = $props()

  const rows = $derived(deploySlide(ov))
  const what = ({ m: { progress: p }, detail }: SlideRow) => (p ? `${short(p.commit)} · ${detail} · started ${ago(p.started)}` : detail)
  const done = $derived(rows.filter((r) => r.state === 'done').length)
</script>

{#if rows.length}
  <section class="slide card" aria-labelledby="slide-title" use:frame={{ title: 'Deploying now', tag: `${done} of ${plural(rows.length, 'machine')} done` }}>
    <h2 id="slide-title" class="sr-only">Deploying now: {done} of {plural(rows.length, 'machine')} done</h2>
    <ul>
      {#each rows as r (r.m.host)}
        <li class={r.state}>
          <a class="host" href={machineLink(r.m.host)}>{r.m.host}</a>
          <span class="meter"><Bar v={r.percent / 100} w={48} live={r.state === 'running'} label="{r.m.host}: how much of the deployment is done" /></span>
          <span class="pct num">{r.state === 'running' || r.state === 'done' ? `${r.percent}%` : ''}</span>
          <span class="left">{r.label}</span>
          <span class="what muted">{what(r)}</span>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .slide {
    margin-bottom: var(--lh);
  }
  ul {
    display: grid;
    gap: var(--lh) 0;
  }
  li {
    display: grid;
    grid-template-columns: minmax(8ch, 16ch) minmax(0, 48ch) 4ch minmax(0, 1fr);
    gap: 0 2ch;
  }
  .host {
    overflow: hidden;
    color: var(--fg-strong);
    font-weight: 700;
    text-overflow: ellipsis;
  }
  .host:hover {
    color: var(--on-accent);
  }
  .meter {
    overflow: hidden;
  }
  .pct {
    color: var(--fg-strong);
    font-weight: 700;
    text-align: right;
  }
  .what {
    grid-column: 2 / -1;
    overflow-wrap: anywhere;
  }
  .done .meter :global(.bar),
  .done .left {
    color: var(--green);
  }
  .failed .left {
    color: var(--red);
  }
  .waiting .left {
    color: var(--fg-muted);
  }
  @media (max-width: 700px) {
    li {
      grid-template-columns: minmax(0, 1fr) auto max-content;
    }
    .meter,
    .what {
      grid-column: 1 / -1;
    }
    .meter {
      grid-row: 2;
    }
  }
</style>
