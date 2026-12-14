$today = Get-Date
$rot = "Normal"

if ($today.Month -eq 12 -and $today.Day -le 26) {
    $rot = "Christmas"
} elseif ($today.Month -eq 10 -and $today.Day -ge 25) {
    $rot = "Halloween"
}

@{
    action = "append"
    switch_rotation = $rot
    tracks = @()
} | ConvertTo-Json -Depth 3 -Compress
