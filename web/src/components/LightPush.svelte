<script lang="ts" module>
  /** What the dialog asked: full, to push only a commit that passed a check here, as full mode does. */
  export const lightPush = $state({ full: false })
</script>

<script lang="ts">
  import PushImpact from './PushImpact.svelte'

  /** The push dialog's body in light mode: pushed as it is, or, for this one push, checked here first. */
</script>

<label class="full">
  <input type="checkbox" bind:checked={lightPush.full} />
  <span>Check this push here first, as in full mode: refused unless the commit passed a check, which builds every machine it changes</span>
</label>
{#if lightPush.full}
  <PushImpact />
{/if}

<style>
  .full {
    display: flex;
    gap: 1ch;
    margin-bottom: var(--lh);
  }
</style>
