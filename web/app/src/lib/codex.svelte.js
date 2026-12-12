// The Codex accounts dialog (components/CodexAccounts.svelte): one sheet
// for the whole page, opened by the command codex-accounts and by the
// buttons that name it.
export const codexUi = $state({ open: false });

export function openCodexAccounts() {
  codexUi.open = true;
}
