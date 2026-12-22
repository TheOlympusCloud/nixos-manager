<script lang="ts">
  import { frame } from '../lib/ascii'
  import { plural } from '../lib/format'
  import { underWay } from '../lib/selfupdate'
  import { loadSelfUpdate, selfUpdate } from '../lib/selfupdate.svelte'
  import { report } from '../lib/ui.svelte'

  /** Settings → Version: what this server runs, whether main has more, and what the last update said. */
  const s = $derived(selfUpdate.status)
  let checking = $state(false)
  async function check() {
    checking = true
    await loadSelfUpdate(true).catch((e) => report(e, 'Cannot check for a new version'))
    checking = false
  }
</script>

{#if s}
  <section class="card" aria-labelledby="set-version" use:frame={{ title: 'Version' }}>
    <h2 id="set-version" class="sr-only">Version</h2>
    <dl class="kv">
      <dt>This server</dt>
      <dd class="mono">{s.version}</dd>
      <dt>Newest</dt>
      <dd>
        {#if s.error}<span class="error-text">Not known: {s.error}</span>
        {:else if s.behind}<a href={s.url} target="_blank" rel="noreferrer">{plural(s.behind, 'commit')} newer</a>
        {:else}The same: up to date{/if}
      </dd>
    </dl>
    <p class="gap"><button disabled={checking} onclick={check}>{checking ? 'Checking…' : 'Check now'}</button></p>
    {#if s.run?.log && (underWay(s) || s.run.state === 'failed')}
      <p class="muted gap">{s.run.state === 'failed' ? 'The last update failed:' : 'The update under way:'}</p>
      <pre class="log">{s.run.log}</pre>
    {/if}
  </section>
{/if}

<style>
  .gap {
    margin-top: var(--lh);
  }
  .log {
    max-height: calc(var(--lh) * 20);
    overflow: auto;
    color: var(--fg-muted);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
