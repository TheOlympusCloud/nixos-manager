<script module lang="ts">
  /** What the delete dialog asks besides yes or no. */
  export const deleteOptions = $state({ remote: false })
</script>

<label class="remote"><input type="checkbox" bind:checked={deleteOptions.remote} /> Also delete it on the remote, if it is there</label>

<style>
  .remote {
    display: flex;
    gap: 1ch;
    align-items: baseline;
  }
</style>
