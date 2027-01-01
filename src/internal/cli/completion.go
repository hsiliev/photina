package cli

import "github.com/hsiliev/photina/src/internal/ui"

const completionHelp = `Tab completion for photina

Bash (add to ~/.bashrc):
  eval "$(photina completion bash)"
  # or install system-wide:
  photina completion bash | sudo tee /etc/bash_completion.d/photina >/dev/null

Zsh (add to ~/.zshrc):
  eval "$(photina completion zsh)"

Open a new shell afterwards. Completes commands, actions, admin|guest,
"all" and the --size values.
`

const completionScript = `# photina tab completion. Enable it for this shell with
#   eval "$(photina completion bash)"      (zsh: photina completion zsh)
# and for every new shell by adding that line to ~/.bashrc (zsh: ~/.zshrc),
# or system-wide with
#   photina completion bash | sudo tee /etc/bash_completion.d/photina >/dev/null
# It completes the name "photina", so run it through the PATH link made by
# scripts/update.sh, not as ./photina.
_photina() {
  local cur=${COMP_WORDS[COMP_CWORD]} prev=${COMP_WORDS[COMP_CWORD-1]}
  local words=
  case $COMP_CWORD in
    1) words='update thumbnails metadata gallery caddy images directory completion' ;;
    2) case ${COMP_WORDS[1]} in
         thumbnails) words='update delete check disk-usage' ;;
         metadata|gallery) words='update delete' ;;
         caddy) words='update' ;;
         images) words='duplicates fix-names split-by-year' ;;
         directory) words='layout' ;;
         completion) words='bash zsh' ;;
       esac ;;
    *) case ${COMP_WORDS[1]}:${COMP_WORDS[2]} in
         gallery:update|gallery:delete) words='admin guest' ;;
         thumbnails:delete) words='all --size --dry-run' ;;
         metadata:delete) words='all' ;;
         thumbnails:disk-usage) words='--list' ;;
         images:duplicates) words='check eliminate' ;;
         images:fix-names) words='--dry-run --max-length' ;;
         directory:layout) words='create cleanup' ;;
       esac
       [[ $prev == --size ]] && words='xs sm me la xl' ;;
  esac
  mapfile -t COMPREPLY < <(compgen -W "$words" -- "$cur")
}
complete -F _photina photina
`

func completion(rest []string) error {
	switch {
	case len(rest) == 0:
		ui.Printf("%s", completionHelp)
	case len(rest) == 1 && rest[0] == "bash":
		ui.Printf("%s", completionScript)
	case len(rest) == 1 && rest[0] == "zsh":
		ui.Printf("autoload -U +X bashcompinit && bashcompinit\n%s", completionScript)
	default:
		return fail()
	}
	return nil
}
