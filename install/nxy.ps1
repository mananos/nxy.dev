# Installs the shell of nxy on Windows, with PowerShell 5.1 or 7:
#   powershell -c "irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1 | iex"
# It downloads the binary of the release, checks its sum and lets it install
# itself. It may be pasted into an open console: it never exits it, and all it
# sets stays inside. A script cut on the way runs nothing.
if ($true) {
  & {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    # releases up to this one bring no shell
    $min = '2.9.0'

    # The same texts as the catalog of nxy, which is not here yet.
    $texts = @{
      es = @{
        'install.system' = 'Este sistema ({system}) no tiene una versión de nxy.'
        'install.channel' = '{channel} no es una opción: usá stable o beta'
        'install.offline' = 'No pude consultar las versiones en GitHub: revisá la conexión y probá de nuevo.'
        'install.none' = 'Todavía no hay ninguna versión de la shell para este sistema.'
        'install.no_stable' = 'Todavía no hay una versión estable de la shell. Para instalar la beta, corré:'
        'install.downloading' = 'Bajando nxy {version}...'
        'install.cut' = 'La descarga no se completó. No se cambió nada.'
        'install.sum' = 'No pude comprobar la suma de la descarga: no coincide o no se publicó. No se cambió nada.'
        'install.run' = 'El programa bajado no arranca. No se cambió nada.'
        'install.failed' = 'No se pudo instalar.'
      }
      en = @{
        'install.system' = 'nxy has no version for this system ({system}).'
        'install.channel' = '{channel} is not an option: use stable or beta'
        'install.offline' = 'Could not ask GitHub for the versions: check the connection and try again.'
        'install.none' = 'There is no version of the shell for this system yet.'
        'install.no_stable' = 'There is no stable version of the shell yet. To install the beta, run:'
        'install.downloading' = 'Downloading nxy {version}...'
        'install.cut' = 'The download did not complete. Nothing was changed.'
        'install.sum' = 'Could not check the checksum of the download: it does not match or was not published. Nothing was changed.'
        'install.run' = 'The downloaded program does not start. Nothing was changed.'
        'install.failed' = 'Could not install.'
      }
    }
    $lang = 'en'
    if ((Get-UICulture).Name -like 'es*') { $lang = 'es' }
    function say($key, $name, $value) {
      $text = $texts[$lang][$key]
      if ($name) { $text = $text.Replace("{$name}", [string]$value) }
      $text
    }
    # The higher a version is, the later its key sorts; empty for what is not one.
    function key($version) {
      if ($version -cnotmatch '^(\d+)\.(\d+)\.(\d+)(-(beta|rc)\.(\d+))?$') { return '' }
      $rank = 2
      if ($Matches[5] -eq 'beta') { $rank = 0 } elseif ($Matches[5] -eq 'rc') { $rank = 1 }
      '{0:D9}{1:D9}{2:D9}{3}{4:D9}' -f [int]$Matches[1], [int]$Matches[2], [int]$Matches[3], $rank, [int]$Matches[6]
    }
    # A GET of what is public, saying nothing of who asks.
    function get($address, $file) {
      $request = @{ Uri = $address; UseBasicParsing = $true; UserAgent = 'nxy'; TimeoutSec = 600 }
      if ($file) { $request.OutFile = $file }
      Invoke-WebRequest @request
    }

    $channel = 'stable'
    $extra = @()
    foreach ($arg in $args) {
      if ($arg -ceq 'stable' -or $arg -ceq 'beta') { $channel = $arg }
      elseif ($arg -ceq '--no-path') { $extra = @('--no-path') }
      else { throw (say 'install.channel' 'channel' $arg) }
    }

    $arch = $env:PROCESSOR_ARCHITEW6432
    if (-not $arch) { $arch = $env:PROCESSOR_ARCHITECTURE }
    if ($env:OS -ne 'Windows_NT' -or ($arch -ne 'AMD64' -and $arch -ne 'ARM64')) {
      throw (say 'install.system' 'system' $arch)
    }
    $suffix = '_windows_' + $arch.ToLowerInvariant() + '.exe'

    # Old systems start without TLS 1.2; what was there is put back.
    $protocol = [Net.ServicePointManager]::SecurityProtocol
    $tmp = $null
    try {
      if ([int]$protocol -ne 0) {
        [Net.ServicePointManager]::SecurityProtocol = $protocol -bor [Net.SecurityProtocolType]::Tls12
      }
      $origin = $env:NXY_UPDATE_URL
      if (-not $origin) { $origin = 'https://api.github.com' }
      try { $list = (get ($origin.TrimEnd('/') + '/repos/mananos/nxy.dev/releases?per_page=100')).Content }
      catch { throw (say 'install.offline') }

      $version = $null
      $url = $null
      $best = ''
      $floor = key $min
      foreach ($found in [regex]::Matches($list, '"browser_download_url": *"([^"]*)"')) {
        $address = $found.Groups[1].Value
        $name = $address.Substring($address.LastIndexOf('/') + 1)
        if (-not ($name.StartsWith('nxy_') -and $name.EndsWith($suffix))) { continue }
        $v = $name.Substring(4, $name.Length - 4 - $suffix.Length)
        $k = key $v
        if (-not $k -or [string]::CompareOrdinal($k, $floor) -le 0) { continue }
        if ($channel -eq 'stable' -and $v.Contains('-')) { continue }
        if ([string]::CompareOrdinal($k, $best) -gt 0) { $best = $k; $version = $v; $url = $address }
      }
      if (-not $url) {
        if ($channel -eq 'beta') { throw (say 'install.none') }
        $line = 'powershell -c "& ([scriptblock]::Create((irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1))) beta"'
        throw ((say 'install.no_stable') + "`n" + $line)
      }

      $tmp = Join-Path ([IO.Path]::GetTempPath()) ('nxy-install-' + [guid]::NewGuid().ToString('N'))
      $null = [IO.Directory]::CreateDirectory($tmp)
      $program = Join-Path $tmp 'nxy.exe'
      $sums = Join-Path $tmp 'checksums.txt'

      Write-Host (say 'install.downloading' 'version' $version)
      try { $null = get $url $program } catch { throw (say 'install.cut') }
      try { $null = get ($url.Substring(0, $url.LastIndexOf('/') + 1) + 'checksums.txt') $sums }
      catch { throw (say 'install.sum') }

      # The sum comes from the same release as the binary: it catches a damaged
      # download, not a release tampered with.
      $asset = $url.Substring($url.LastIndexOf('/') + 1)
      $want = $null
      foreach ($line in [IO.File]::ReadAllLines($sums)) {
        $fields = -split $line
        if ($fields.Count -eq 2 -and $fields[1] -ceq $asset) { $want = $fields[0] }
      }
      $stream = [IO.File]::OpenRead($program)
      try { $got = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($stream)).Replace('-', '') }
      finally { $stream.Dispose() }
      if (-not $want -or $got -ne $want) { throw (say 'install.sum') }

      # what the program writes to its errors is not one of PowerShell
      $ErrorActionPreference = 'Continue'
      $code = 1
      try { $null = & $program version; $code = $LASTEXITCODE } catch { }
      if ($code -ne 0) { throw (say 'install.run') }
      # it says by itself why it could not
      & $program update --setup --channel $channel @extra
      if ($LASTEXITCODE -ne 0) { throw (say 'install.failed') }
    }
    finally {
      [Net.ServicePointManager]::SecurityProtocol = $protocol
      # Windows may hold a program for a moment after it ends: it insists for a few
      # seconds, and what still stays is a temporary
      for ($tries = 0; $tmp -and [IO.Directory]::Exists($tmp) -and $tries -lt 40; $tries++) {
        if ($tries) { Start-Sleep -Milliseconds 250 }
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
      }
    }
  } @args
}
