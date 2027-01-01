& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $base = 'https://github.com/shaps80/rig/releases'
    $arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $arch = $arch.ToLowerInvariant()
    if ($arch -notin @('amd64','arm64')) { throw 'Unsupported CPU' }
    $asset = "rig-windows-$arch.exe"
    $dir = if ($env:RIG_BIN_DIR) { $env:RIG_BIN_DIR } else { Join-Path $HOME '.local\bin' }
    $dest = Join-Path $dir 'rig.exe'
    if (Test-Path -LiteralPath $dest) { throw "$dest already exists. Use 'rig update self' for an existing Rig installation." }
    [void][IO.Directory]::CreateDirectory($dir)
    $tmp = Join-Path $dir ("rig-" + [guid]::NewGuid() + ".exe")
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$base/latest/download/checksums.txt?check=$([guid]::NewGuid())" -OutFile "$tmp.txt"
        $sums = Get-Content -LiteralPath "$tmp.txt"
        if ($sums[0] -notmatch '^# (v\d+\.\d+\.\d+)$') { throw 'Invalid release' }
        $version = $Matches[1]
        $line = $sums | Where-Object { $_.EndsWith("  $asset") }
        if (!$line) { throw 'Missing checksum' }
        Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$version/$asset" -OutFile $tmp
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $tmp).Hash -ne $line.Split(' ')[0]) { throw 'Checksum mismatch' }
        if ((& $tmp --version) -ne "rig $version") { throw 'Invalid version' }
        [IO.File]::Move($tmp,$dest)
    } finally {
        if (Test-Path -LiteralPath "$tmp.txt") { Remove-Item -LiteralPath "$tmp.txt" }
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp }
    }
    Write-Host "Installed Rig $version to $dest"
    if (!$env:RIG_BIN_DIR) {
        $path = [Environment]::GetEnvironmentVariable('Path','User')
        if ($dir -notin ($path -split ';')) {
            [Environment]::SetEnvironmentVariable('Path',("$dir;" + $path),'User')
        }
        $env:Path = "$dir;" + $env:Path
    }
    $command = Get-Command rig -ErrorAction SilentlyContinue
    if ($command -and $command.Path -eq $dest) {
        Write-Host "Run 'rig install' to get started."
    } else {
        Write-Host "To get started, run"
        Write-Host "  & '$($dest.Replace("'", "''"))' install"
    }
}
