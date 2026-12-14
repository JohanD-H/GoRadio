# Read JSON state from Go via stdin
$stateJson = $input | Out-String
if ([string]::IsNullOrWhiteSpace($stateJson)) { exit 0 }

$state = $stateJson | ConvertFrom-Json

# Only inject the hourly break if less than 15 minutes (900s) remain on the current track
if ($state.remaining_sec -lt 900) {
    $response = @{
        action = "insert_top"
        tracks = @(
            @{ file_path = "C:/Music/Commercials/ad1.mp3"; artist = "Commercial"; title = "Ad 1"; category = "Ad" },
            @{ file_path = "C:/Music/News/news.mp3";        artist = "News";       title = "Hourly News"; category = "News" },
            @{ file_path = "C:/Music/Commercials/ad2.mp3"; artist = "Commercial"; title = "Ad 2"; category = "Ad" },
            @{ file_path = "C:/Music/Weather/weather.mp3";  artist = "Weather";    title = "Weather"; category = "Weather" },
            @{ file_path = "C:/Music/Commercials/ad3.mp3"; artist = "Commercial"; title = "Ad 3"; category = "Ad" }
        )
    }
    # Output clean JSON back to Go's stdout
    $response | ConvertTo-Json -Depth 4 -Compress
}
