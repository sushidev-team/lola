<script lang="ts">
  import Modal from "./Modal.svelte";
  import Select from "./Select.svelte";
  let { onOuterClose }: { onOuterClose: () => void } = $props();
  let inner = $state(true);
</script>

<Modal title="Outer" onClose={onOuterClose}>
  <p>Guarded form</p>
  {#if inner}
    <Modal title="Inner" onClose={() => (inner = false)}>
      <Select aria-label="Kind" value="a"><option value="a">A</option><option value="b">B</option></Select>
    </Modal>
  {/if}
</Modal>
