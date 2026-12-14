# Example: Download latest hourly news MP3, index it into "News", and play it next
Invoke-WebRequest -Uri "https://example.com" -OutFile "C:/Music/News/latest_news.mp3"

$response = @{
    scan = @{
        directory = "C:/Music/News"
        category  = "News"
        clean     = $true
    }
    action = "insert_top"
    tracks = @(
        @{ category = "News" }
    )
}
$response | ConvertTo-Json -Depth 4 -Compress
