<script lang="ts">
  import { notice, underWay } from '../lib/selfupdate'
  import { pollSelfUpdate, selfUpdate, startSelfUpdate } from '../lib/selfupdate.svelte'
  import Icon from './Icon.svelte'

  /** Above every view: a new version of nixos-manager, its update under way, or how that failed. */
  const status = $derived(selfUpdate.status)
  const n = $derived(notice(status, selfUpdate.loaded))
  const busy = $derived(underWay(status))
  $effect(() => pollSelfUpdate(busy ? 2_000 : 600_000))

  let starting = $state(false)
  async function update() {
    starting = true
    await startSelfUpdate()
    starting = false
  }
</script>

<div role="status">
  {#if n}
    <div class="banner {n.tone}">
      <Icon name={n.tone === 'err' ? 'alert' : n.tone === 'busy' ? 'refresh' : 'info'} />
      <span class="text">{n.text}</span>
      {#if n.tone === 'err' || n.tone === 'busy'}<a href="#/settings">{n.tone === 'err' ? 'See why' : 'Log'}</a>{/if}
      {#if status?.url && n.tone === 'accent' && n.action !== 'reload'}<a href={status.url} target="_blank" rel="noreferrer">What’s new</a>{/if}
      {#if n.action === 'update'}
        <button class="primary" disabled={starting} onclick={update}>{n.tone === 'err' ? 'Try again' : 'Update now'}</button>
      {:else if n.action === 'howto'}
        <a href="https://github.com/TheOlympusCloud/nixos-manager#update-from-the-web-interface" target="_blank" rel="noreferrer">How to update</a>
      {:else if n.action === 'reload'}
        <button class="primary" onclick={() => location.reload()}>Reload</button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .banner {
    display: flex;
    flex: none;
    flex-wrap: wrap;
    gap: 0 2ch;
    padding: 0 1ch;
    background: var(--bg-hover);
  }
  .banner :global(.ic) {
    color: var(--accent);
  }
  .err :global(.ic),
  .err .text {
    color: var(--red);
  }
</style>
