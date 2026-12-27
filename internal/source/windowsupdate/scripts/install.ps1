$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ids = @({{IDS}})
$out = {{OUT}}
$session = New-Object -ComObject Microsoft.Update.Session
$searcher = $session.CreateUpdateSearcher()
$searchResult = $searcher.Search("IsInstalled=0 and IsHidden=0 and Type='Software'")
$results = @()
foreach ($id in $ids) {
  try {
    $update = @($searchResult.Updates | Where-Object { $_.Identity.UpdateID -eq $id })[0]
    if (-not $update) {
      $results += [pscustomobject]@{ UpdateID = $id; Title = $null; ResultCode = -1; RebootRequired = $false; HResult = 0; Message = 'Update is no longer available' }
      continue
    }
    $coll = New-Object -ComObject Microsoft.Update.UpdateColl
    $coll.Add($update) | Out-Null
    if (-not $update.IsDownloaded) {
      $downloader = $session.CreateUpdateDownloader()
      $downloader.Updates = $coll
      $downloader.Download() | Out-Null
    }
    $installer = $session.CreateUpdateInstaller()
    $installer.Updates = $coll
    $install = $installer.Install()
    $results += [pscustomobject]@{ UpdateID = $id; Title = $update.Title; ResultCode = $install.ResultCode; RebootRequired = [bool]$install.RebootRequired; HResult = $install.HResult; Message = $null }
  } catch {
    $results += [pscustomobject]@{ UpdateID = $id; Title = $null; ResultCode = -1; RebootRequired = $false; HResult = 0; Message = $_.Exception.Message }
  }
}
$json = $results | ConvertTo-Json -Depth 4
[System.IO.File]::WriteAllText($out, $json, (New-Object System.Text.UTF8Encoding($false)))
