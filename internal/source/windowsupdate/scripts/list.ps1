$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$session = New-Object -ComObject Microsoft.Update.Session
$searcher = $session.CreateUpdateSearcher()
$result = $searcher.Search("IsInstalled=0 and IsHidden=0 and Type='Software'")
foreach ($u in $result.Updates) {
  [pscustomobject]@{
    UpdateID = $u.Identity.UpdateID
    Title = $u.Title
    KB = ($u.KBArticleIDs -join ',')
    Severity = $u.MsrcSeverity
    SizeMB = [math]::Round($u.MaxDownloadSize / 1MB, 1)
    Downloaded = $u.IsDownloaded
    RebootBehavior = $u.InstallationBehavior.RebootBehavior
  } | ConvertTo-Json -Compress -Depth 4
}
# A summary line, so "the search found nothing" and "the search printed
# nothing" are distinguishable — otherwise both are 0 bytes of output plus an
# empty item list. Read by parseListMarker; skipped by parseWindowsUpdates.
[pscustomobject]@{
  __list = 'windows-update'
  count = @($result.Updates).Count
} | ConvertTo-Json -Compress
