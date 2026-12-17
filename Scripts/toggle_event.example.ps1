@{
    switch_rotation = "Christmas"
    toggle_events   = @(
        @{ name = "Christmas Hourly Jingle"; enabled = $true },
        @{ name = "Regular Top of Hour";     enabled = $false }
    )
    action = "append"
    tracks = @()
} | ConvertTo-Json -Depth 4 -Compress
