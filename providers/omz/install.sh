#!/bin/sh
set -eu
dir=$1
if [ -e "$dir" ] || [ -L "$dir" ]; then
    echo "Installation path already exists • $dir" >&2
    exit 1
fi

git clone --progress --depth 1 --branch master https://github.com/ohmyzsh/ohmyzsh.git "$dir"
test -f "$dir/oh-my-zsh.sh"

# Use the starter only for a new shell. Never replace a file or dangling link.
rc=${ZDOTDIR:-$HOME}/.zshrc
if [ ! -e "$rc" ] && [ ! -L "$rc" ]; then
    mkdir -p "${rc%/*}"
    set -C
    if [ "$dir" = "$HOME/.oh-my-zsh" ]; then
        cat "$dir/templates/zshrc.zsh-template" > "$rc"
    else
        zsh -fc 'printf "export ZSH=%q\n" "$1"' rig "$dir" > "$rc"
        printf '%s\n' 'source "$ZSH/oh-my-zsh.sh"' >> "$rc"
    fi
fi
