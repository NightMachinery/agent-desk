package cli

// Shell functions for the Codex accounts: the desk keeps
// <desk>/shell/codex-accounts.zsh, one function per account signed in on
// this machine, codex-<alias>, which runs the user's `codex` on that
// account (`agent-desk codex home` readies the account's own Codex home).
// A zsh startup file sources it when it exists. The file is rewritten on
// each sign-in and forget, and checked on the server's Codex timer.
//
// Every zsh may load it, sandboxed agent shells included, so loading it
// forks nothing, writes nothing and prints nothing: a list, one function,
// and a loop over the list. A name some other command already has is left
// to it (agent_desk_codex_skipped lists those).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

func (a *App) codexShellPath() string {
	return filepath.Join(a.Home, "shell", "codex-accounts.zsh")
}

// codexShell is the file's text for these aliases.
func codexShell(aliases []string) string {
	var b strings.Builder
	b.WriteString(`# Written by agent-desk: one function per Codex account signed in on this
# machine, codex-<alias>, which runs your codex on that account. Rewritten on
# each sign-in and forget; do not edit. A name another command has already
# is left to it and listed in agent_desk_codex_skipped.
`)
	fmt.Fprintf(&b, "typeset -ga agent_desk_codex_accounts=(%s)\n", strings.Join(aliases, " "))
	b.WriteString(`typeset -ga agent_desk_codex_skipped=()

function agent-desk-codex-run {
    : "usage: agent-desk-codex-run <alias> [codex args...]
Run codex on a Codex account signed in on the desk, in its own Codex home."
    local alias="$1" out codex_home ret
    shift
    #: The answer is the account (auto picks one) and its Codex home, tab-separated.
    out="$(command agent-desk codex home "${alias}")" || return $?
    alias="${out%%$'\t'*}"
    codex_home="${out#*$'\t'}"
    if [[ -n "${codex_home}" ]] ; then
        CODEX_HOME="${codex_home}" codex "$@"
    else
        #: The account in use: the main Codex home has its login.
        codex "$@"
    fi
    ret=$?
    command agent-desk codex home "${alias}" --save >/dev/null 2>&1
    return ${ret}
}

function codex-auto {
    : "usage: codex-auto [codex args...]
Run codex on the Codex account here with the most quota left."
    agent-desk-codex-run auto "$@"
}

() {
    local alias name
    for alias in "${agent_desk_codex_accounts[@]}" ; do
        name="codex-${alias}"
        if (( ${+commands[${name}]} )) || { (( ${+functions[${name}]} )) && [[ "${functions[${name}]}" != *agent-desk-codex-run* ]] } ; then
            agent_desk_codex_skipped+=("${name}")
            continue
        fi
        functions[${name}]="agent-desk-codex-run ${alias} \"\$@\""
    done
}
`)
	return b.String()
}

// writeCodexShell brings the file up to date with the accounts signed in
// here; it writes only on a change, and nothing on a machine that never had
// an account.
func (a *App) writeCodexShell() error {
	accounts, err := codexacct.List(a.codexHome())
	if err != nil {
		return err
	}
	path := a.codexShellPath()
	old, readErr := os.ReadFile(path)
	if len(accounts) == 0 && readErr != nil {
		return nil
	}
	var aliases []string
	for _, acc := range accounts {
		if acc.Problem == "" {
			aliases = append(aliases, acc.Alias)
		}
	}
	text := []byte(codexShell(aliases))
	if readErr == nil && bytes.Equal(old, text) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, text, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// cmdCodexHome is `agent-desk codex home <alias>|auto [--save]`: ready the
// account's own Codex home and print the account and the home, tab-separated
// (the home "" for the account in use); auto picks the account with the most
// quota left. With --save, keep a login refreshed there.
func (a *App) cmdCodexHome(args []string) error {
	o, err := parse(args, []string{"save"}, nil, 1, 1)
	if err != nil {
		return err
	}
	alias := o.pos[0]
	if alias == "auto" && !o.bools["save"] {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pick, why := a.codexLeastUsed(ctx)
		if pick == "" {
			return errors.New("no Codex account is signed in here")
		}
		fmt.Fprintf(a.Stderr, "codex-auto: %s (%s)\n", pick, why)
		alias = pick
	}
	if o.bools["save"] {
		_, err := codexacct.Reconcile(a.codexHome(), alias)
		return err
	}
	dir, err := codexacct.PrepareHome(a.codexHome(), alias)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "%s\t%s\n", alias, dir)
	return nil
}

// codexLeastUsed picks the signed-in account with the most room: the one
// whose fullest account-wide window is the least used (the next fullest
// breaks a tie, then the active account, then the name). The reserve does
// not count: it is kept for exactly this, the user's own chats. Without
// readings it is the active account.
func (a *App) codexLeastUsed(ctx context.Context) (string, string) {
	accounts, err := codexacct.List(a.codexHome())
	if err != nil || len(accounts) == 0 {
		return "", ""
	}
	used := map[string][]float64{} // alias -> its windows' used %, fullest first
	if client, err := a.keeperClient(); err == nil {
		if readings, err := client.Accounts(ctx); err == nil {
			for _, r := range readings {
				alias, ok := strings.CutPrefix(r.ID, "codex:")
				if !ok || r.Verdict == "signed_out" {
					continue
				}
				var ws []float64
				for _, w := range r.Windows {
					if w.Scope == "account" && w.UsedPercent != nil {
						ws = append(ws, *w.UsedPercent)
					}
				}
				if r.Verdict == "blocked" {
					ws = append(ws, 100)
				}
				sort.Sort(sort.Reverse(sort.Float64Slice(ws)))
				used[alias] = ws
			}
		}
	}
	best, bestWhy := "", ""
	var bestUse []float64
	bestActive := false
	for _, acc := range accounts {
		ws, read := used[acc.Alias]
		if acc.Problem != "" || (!read && len(used) > 0) {
			continue
		}
		better := best == ""
		if !better {
			switch c := compareUse(ws, bestUse); {
			case c < 0:
				better = true
			case c == 0:
				better = acc.Active && !bestActive
			}
		}
		if better {
			best, bestUse, bestActive = acc.Alias, ws, acc.Active
			bestWhy = "the most quota left"
			if len(used) == 0 {
				bestWhy = "no quota readings; the account in use"
			}
		}
	}
	if len(used) == 0 {
		if active, _ := codexacct.Active(a.codexHome()); active != "" {
			return active, "no quota readings; the account in use"
		}
	}
	switch {
	case len(bestUse) > 0 && bestUse[0] >= 100:
		bestWhy = "every account here is out of quota; this one has the least used next window"
	case len(bestUse) > 0:
		bestWhy = fmt.Sprintf("its fullest window is %.0f%% used, the least here", bestUse[0])
	}
	return best, bestWhy
}

// compareUse orders two accounts' windows (fullest first): less used first.
func compareUse(x, y []float64) int {
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			if x[i] < y[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
