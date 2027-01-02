package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

var poshGitPackage = packageRef{"psgallery", "posh-git"}

const galleryCheck = `$ErrorActionPreference = 'Stop'
if ((Get-PSResourceRepository -Name PSGallery).Uri.AbsoluteUri.TrimEnd('/') -ne 'https://www.powershellgallery.com/api/v2') { throw 'Unexpected PowerShell Gallery source' }
`

func pwshProbe(script string) string {
	shell, err := executable("pwsh", "pwsh")
	if err != nil {
		return ""
	}
	output, err := probe(shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(output)
}

func poshGitVersion() string {
	return pwshProbe(`Get-Module -ListAvailable -Name posh-git | Select-Object -First 1 | ForEach-Object { $_.Version.ToString() }`)
}

func poshGitOwner() ownership {
	result := pwshProbe(galleryCheck + `
$m = Get-Module -ListAvailable -Name posh-git | Select-Object -First 1
$p = Get-InstalledPSResource -Name posh-git -Scope CurrentUser -Version $m.Version.ToString() | Select-Object -First 1
if ($p.Repository -eq 'PSGallery' -and ([string]$p.RepositorySourceLocation).TrimEnd('/') -eq 'https://www.powershellgallery.com/api/v2' -and (Join-Path $p.InstalledLocation "posh-git/$($m.Version)") -eq $m.ModuleBase) { 'PSGallery' }
`)
	if result != "PSGallery" {
		return ownership{Problem: "Unverified posh-git installation"}
	}
	return ownership{Detail: managerNames[poshGitPackage.Manager]}
}

func latestPoshGit() string {
	return pwshProbe(galleryCheck + `(Find-PSResource -Repository PSGallery -Name posh-git).Version.ToString()`)
}

func installPoshGit(ctx context.Context, target string) error {
	shell, err := executable("pwsh", "pwsh")
	if err != nil {
		return fmt.Errorf("PowerShell 7 required")
	}
	if target != "" && !stable("v"+target) {
		return fmt.Errorf("invalid posh-git version")
	}
	cmd := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", galleryCheck+`
$options = @{}
if ($env:RIG_POSH_VERSION) { $options.Version = "[$env:RIG_POSH_VERSION]" }
Install-PSResource -Name posh-git -Scope CurrentUser -Repository PSGallery -TrustRepository -Confirm:$false @options`)
	cmd.Env = append(os.Environ(), "RIG_POSH_VERSION="+target)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("PowerShell Gallery could not install posh-git")
	}
	if info := poshGitOwner(); info.Problem != "" {
		return fmt.Errorf("%s", info.Problem)
	}
	return nil
}
