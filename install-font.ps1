param([string[]]$Fonts = @('JetBrainsMono'))
# usage: install-font.ps1 JetBrainsMono FiraCode CascadiaCode Meslo Hack Iosevka UbuntuMono RobotoMono VictorMono GeistMono SourceCodePro
$ErrorActionPreference = 'Stop'
$dest = Join-Path $env:LOCALAPPDATA 'Microsoft\Windows\Fonts'
$reg  = 'HKCU:\Software\Microsoft\Windows NT\CurrentVersion\Fonts'
New-Item -ItemType Directory -Force $dest | Out-Null
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

foreach ($f in $Fonts) {
    $tmp = Join-Path $env:TEMP "herossh-font-$f"
    $zip = Join-Path $tmp "$f.zip"
    New-Item -ItemType Directory -Force $tmp | Out-Null
    Write-Host "  [*] downloading $f Nerd Font..."
    try {
        Invoke-WebRequest "https://github.com/ryanoasis/nerd-fonts/releases/latest/download/$f.zip" -OutFile $zip -UseBasicParsing
        Expand-Archive $zip -DestinationPath $tmp -Force
    } catch { Write-Host "  [!] $f : $($_.Exception.Message)" -ForegroundColor Yellow; continue }

    $installed = 0; $skipped = 0
    Get-ChildItem $tmp -Include '*.ttf','*.otf' -Recurse | Where-Object { $_.Name -match 'NerdFont' } | ForEach-Object {
        $target = Join-Path $dest $_.Name
        if (Test-Path $target) { $skipped++; return }
        try {
            Copy-Item $_.FullName $target -Force -ErrorAction Stop
            New-ItemProperty -Path $reg -Name "$($_.BaseName) (TrueType)" -Value $target -PropertyType String -Force | Out-Null
            $installed++
        } catch { Write-Host "  [!] skip: $($_.Exception.Message)" -ForegroundColor Yellow }
    }
    Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
    Write-Host "  [+] $f installed: $installed  already present: $skipped"
}
