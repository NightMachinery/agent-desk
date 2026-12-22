<script>
  // The window with one pane filled in: the sidebar ('side') or the list.
  let { pane } = $props();
</script>

<svg width="15" height="12" viewBox="0 0 15 12" aria-hidden="true"
  ><rect x="0.75" y="0.75" width="13.5" height="10.5" rx="2" fill="none" stroke="currentColor" stroke-width="1.3" /><rect
    x={pane === 'side' ? 1.5 : 5}
    y="1.5"
    width={pane === 'side' ? 3.5 : 4}
    height="9"
    fill="currentColor"
  /></svg
>
