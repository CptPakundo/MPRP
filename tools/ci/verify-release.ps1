# Checks a release the way a user gets it, in two stages (release.yml runs both, making the release public between them).
#   -Stage draft:  the eighteen files (the program files also under the former name), each program's checksum and
#                  build record, the exe's version details.
#   -Stage public: that it is the latest release, and a real self-update from the release before it (in a data folder
#                  of its own, with no window and presence off); this needs the release to be public.
param([Parameter(Mandatory)][string]$Version, [ValidateSet('draft', 'public')][string]$Stage = 'public')
$ErrorActionPreference = 'Stop'
$repo = $env:GITHUB_REPOSITORY
$tag = "v$Version"
$work = Join-Path $env:RUNNER_TEMP ('verify-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Path $work | Out-Null
$failures = New-Object System.Collections.ArrayList
function Check([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "PASS  $what" } else { Write-Host "FAIL  $what"; [void]$failures.Add($what) }
}
# only the copies started from this check's folder (an installed program is never touched)
function Ours { Get-Process -Name $procNames -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith($work) } }
function WaitFor([scriptblock]$cond, [int]$seconds, [string]$what) {
  $end = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $end) { try { if (& $cond) { return $true } } catch {}; Start-Sleep -Milliseconds 500 }
  Write-Host "timed out: $what"; return $false
}

$programs = 'MPRP.exe', 'MPRP-linux-amd64', 'MPRP-linux-arm64', 'MPRP-macos.zip'
# the program's former name (tools/ci/former-names.txt): each program file is published under it too, and the release
# before this one may still read the former environment variables
$formerFile = @{}; $formerEnv = @{}
foreach ($line in Get-Content (Join-Path $PSScriptRoot 'former-names.txt')) {
  $w = $line.Trim() -split '\s+'
  if ($w[0] -eq 'file') { $formerFile[$w[1]] = $w[2] } elseif ($w[0] -eq 'env') { $formerEnv[$w[1]] = $w[2] }
}
$formerPrograms = @($programs | Where-Object { $formerFile.ContainsKey($_) } | ForEach-Object { $formerFile[$_] })
# the process names of the copies this check starts (a copy updated from the former version keeps its process name
# after it renamed its file)
$procNames = @('MPRP') + @($formerFile.Values | Where-Object { $_ -like '*.exe' } | ForEach-Object { $_ -replace '\.exe$', '' })
$rel = Join-Path $work 'release'
# Fetch TAG DIR [gh's options]: downloads the files of a release into a new folder
function Fetch($t, $dir) {
  New-Item -ItemType Directory -Path $dir | Out-Null
  gh release download $t --repo $repo --dir $dir @args
  if ($LASTEXITCODE -ne 0) { throw "the files of $t could not be downloaded" }
}
try {
  Fetch $tag $rel
  if ($Stage -eq 'draft') {
    $all = @($programs + $formerPrograms)
    $want = @($all + ($all | ForEach-Object { "$_.sha256" }) + 'LICENSE', 'THIRD-PARTY-NOTICES.md') | Sort-Object
    $got = @(Get-ChildItem $rel | ForEach-Object Name) | Sort-Object
    Check (($want -join ',') -eq ($got -join ',')) "the release has its $($want.Count) files ($($got -join ', '))"
    # the copies under the former names are the program files byte for byte (so the rebuild comparison covers them)
    foreach ($f in $programs) {
      if (-not $formerFile.ContainsKey($f)) { continue }
      $same = (Get-FileHash (Join-Path $rel $f)).Hash -eq (Get-FileHash (Join-Path $rel $formerFile[$f])).Hash
      Check $same "$($formerFile[$f]) is the same file as $f"
    }
    # each copy under a former name carries a label that says what it is (release.yml sets it; the release page shows
    # it in place of the name)
    $draft = (gh api "repos/$repo/releases?per_page=30") -join "`n" | ConvertFrom-Json | Where-Object { $_.tag_name -eq $tag } | Select-Object -First 1
    foreach ($n in @($formerPrograms + ($formerPrograms | ForEach-Object { "$_.sha256" }))) {
      $label = [string](@($draft.assets) | Where-Object { $_.name -eq $n } | Select-Object -First 1).label
      Check ($label -like 'Former name*') "$n has its label ($label)"
    }
    foreach ($f in $all) {
      $path = Join-Path $rel $f
      $line = (Get-Content "$path.sha256" -Raw).Trim()
      $hash = (Get-FileHash $path -Algorithm SHA256).Hash.ToLower()
      Check ($line -eq "$hash  $f") "$f matches its checksum"
      gh attestation verify $path --repo $repo --signer-workflow "$repo/.github/workflows/release.yml" | Out-Host
      Check ($LASTEXITCODE -eq 0) "$f has a valid build record from this repository"
    }
    $vi = (Get-Item (Join-Path $rel 'MPRP.exe')).VersionInfo
    Check ($vi.ProductVersion -eq $Version -and $vi.FileVersion -like "$Version*") "the exe's version details say $Version ($($vi.FileVersion))"
  } else {
    $latest = gh release view --repo $repo --json tagName --jq .tagName
    Check ($latest -eq $tag) "it is the latest release ($latest)"

    # a real self-update: the previous release's exe finds this one on GitHub, downloads it, checks it and restarts as it
    $prev = gh release list --repo $repo --exclude-drafts --exclude-pre-releases --limit 20 --json tagName --jq '.[].tagName' | Where-Object { $_ -ne $tag } | Select-Object -First 1
    Write-Host "previous release: $prev"
    $dir = Join-Path $work 'update'
    # the previous release may still be one of the former name: its exe then has the former file name, and it fetches
    # this release's copy under that name when it updates itself
    $exeName = 'MPRP.exe'
    $prevFiles = @(gh release view $prev --repo $repo --json assets --jq '.assets[].name')
    if ($prevFiles -notcontains $exeName -and $formerFile.ContainsKey($exeName)) { $exeName = $formerFile[$exeName] }
    Write-Host "previous release's exe: $exeName"
    Fetch $prev $dir --pattern $exeName
    $app = Join-Path $dir $exeName
    $home_ = Join-Path $work 'home'; New-Item -ItemType Directory -Path $home_ | Out-Null
    Set-Content (Join-Path $home_ 'config.json') '{"app":{"openWindow":false,"startPresence":false,"checkUpdates":false,"welcomeSeen":true}}'
    # the same data folder for the previous version and the updated one, under both names of each variable
    foreach ($v in @{ MPRP_HOME = $home_; MPRP_BROWSER = 'none' }.GetEnumerator()) {
      Set-Item "env:$($v.Key)" $v.Value
      if ($formerEnv.ContainsKey($v.Key)) { Set-Item "env:$($formerEnv[$v.Key])" $v.Value }
    }
    function Ipc { $f = Join-Path $home_ 'ipc.json'; if (Test-Path $f) { try { return Get-Content $f -Raw | ConvertFrom-Json } catch {} }; return $null }
    function Api([string]$name) {
      $i = Ipc
      Invoke-RestMethod -Uri "http://127.0.0.1:$($i.port)/api/$name" -Method Post -Headers @{ 'X-Token' = $i.token } -Body '{}' -ContentType 'application/json' -TimeoutSec 120
    }
    function Ping { $j = Ipc; if ($null -eq $j) { return $null }; (Invoke-RestMethod "http://127.0.0.1:$($j.port)/api/ping" -TimeoutSec 2).version }
    $p = Start-Process $app -ArgumentList '--background' -PassThru
    Check (WaitFor { (Ping) -eq $prev.TrimStart('v') } 30 'old version up') "$prev starts"
    # A rate-limited GitHub API makes the previous release fall back to the website, and a version of the former name
    # does not follow the website's redirect after the rename: so a check that offers nothing is tried a few times
    for ($try = 1; $try -le 4; $try++) {
      $u = Api 'update-check'
      if ($u.newer -eq $true -and $u.latest -eq $Version) { break }
      Write-Host "update check $try offered $($u.latest) (newer: $($u.newer)); trying again"
      if ($try -lt 4) { Start-Sleep -Seconds 30 }
    }
    Check ($u.newer -eq $true -and $u.latest -eq $Version) "$prev is offered $Version (offered $($u.latest))"
    Api 'update-install' | Out-Null
    Check ($p.WaitForExit(60000)) "$prev exits to update"
    Check (WaitFor { (Ping) -eq $Version } 60 'new version up') "$Version runs after the update"
    # a copy of the former file name renames its file to MPRP.exe once the hand-over is over (about a minute after it
    # started: the old copy can put its own file back until then)
    if ($exeName -ne 'MPRP.exe') {
      $renamed = Join-Path $dir 'MPRP.exe'
      Check (WaitFor { (Test-Path $renamed) -and -not (Test-Path $app) } 150 'rename') "the updated copy renamed $exeName to MPRP.exe"
      if (Test-Path $renamed) { $app = $renamed }
      Check ((Ping) -eq $Version) "$Version still runs after the rename"
    }
    Check ((Get-FileHash $app).Hash -eq (Get-FileHash (Join-Path $rel 'MPRP.exe')).Hash) 'the updated file is the released exe'
    try { Api 'quit' | Out-Null } catch {}
    Check (WaitFor { -not (Ours) } 20 'quit') 'the updated program quits'
    Write-Host '--- log of the updated copy ---'
    # (the previous version logs under its own name, which may be the former one)
    Get-ChildItem $home_ -Filter '*.log' | ForEach-Object { Write-Host "[$($_.Name)]"; Get-Content $_.FullName | Write-Host }
  }
}
catch { Write-Host "ERROR $_"; [void]$failures.Add("exception: $_") }
finally { Ours | Stop-Process -Force }
if ($failures.Count) {
  Write-Host "::error title=Release check failed::$($failures -join '; ')"
  Write-Host "`n$($failures.Count) check(s) failed:"; $failures | ForEach-Object { Write-Host " - $_" }; exit 1
}
Write-Host "`nThe release checks out ($Stage)."
