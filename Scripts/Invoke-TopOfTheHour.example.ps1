# GoRadio Top-of-the-Hour Assembler (Combines Jingles, Optional News, and Weather)
param(
    [switch]$IncludeNews,                   # Pass on even hours; omit on odd hours for weather-only
    [int]$MaxRemainingMinutes = 15,         # Skip top-of-the-hour if current track has > N minutes left (0 = always queue)
    [string]$WeatherArtist = "Weather",     # e.g., "NOAA Weather" or "Open-Meteo Weather"
    [string]$ReadyNewsFile    = "$env:TEMP\goradio_news_ready.mp3",
    [string]$ReadyWeatherFile = "$env:TEMP\goradio_weather_ready.wav",
    [string]$NewsFallbackText    = "Sorry, the news could not be retrieved.",
    [string]$WeatherFallbackText = "Sorry, the weather data was not retrieved.",
    [string]$Voice = "VW Julie",
    [string]$BalconPath = "$PSScriptRoot\..\bin\balcon.exe",
    [int]$MaxAgeMinutes = 45
)

$ErrorActionPreference = "Stop"

function Speak-FallbackWav([string]$Text, [string]$TargetWav) {
    $stamp     = (Get-Date).ToString("yyyyMMdd_HHmmss_fff")
    $tempTxt   = "$env:TEMP\goradio_fb_$stamp.txt"
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($tempTxt, $Text, $utf8NoBom)

    try {
        if (Test-Path $BalconPath) {
            & $BalconPath -n $Voice -f $tempTxt -enc utf8 -w $TargetWav | Out-Null
            if ($LASTEXITCODE -ne 0 -or -not (Test-Path $TargetWav)) {
                throw "balcon.exe failed (exit $LASTEXITCODE)"
            }
        } else {
            Add-Type -AssemblyName System.Speech
            $synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
            try { $synth.SelectVoice($Voice) } catch {}
            $synth.SetOutputToWaveFile($TargetWav)
            $synth.Speak($Text)
            $synth.Dispose()
        }
    } finally {
        Remove-Item $tempTxt -Force -ErrorAction SilentlyContinue
    }
}

function Get-RandomJingle([string[]]$Pool) {
    return ($Pool | Get-Random)
}

try {
    # 0. Check current track remaining time from GoRadio's stdin JSON
    if ($MaxRemainingMinutes -gt 0) {
        $rawStdin = ($input | Out-String).Trim()
        if ($rawStdin) {
            try {
                $npState = $rawStdin | ConvertFrom-Json
                if ($npState.is_playing -and ($npState.remaining_sec -gt ($MaxRemainingMinutes * 60))) {
                    # Returning empty output tells GoRadio to log SKIPPED cleanly
                    exit 0
                }
            } catch {}
        }
    }

    $now   = Get-Date
    $stamp = $now.ToString("yyyyMMdd_HHmmss_fff")

    # Clean up old playback files older than 30 minutes
    Get-ChildItem -Path $env:TEMP -Filter "goradio_toh_play_*" -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -lt $now.AddMinutes(-30) } |
        Remove-Item -Force -ErrorAction SilentlyContinue

    # Build jingle pool (include "Halloween Jingle" Oct 1 - Nov 1)
    $jinglePool = @("Jingle")
    if (($now.Month -eq 10) -or ($now.Month -eq 11 -and $now.Day -eq 1)) {
        $jinglePool += "Halloween Jingle"
    }

    $tracks = @()
    $tracks += @{ category = (Get-RandomJingle $jinglePool) }

    # 1. Optional News Segment (Even Hours)
    if ($IncludeNews) {
        $newsIsFresh = (Test-Path $ReadyNewsFile) -and ((($now - (Get-Item $ReadyNewsFile).LastWriteTime).TotalMinutes) -lt $MaxAgeMinutes)
        if ($newsIsFresh) {
            $playNews = "$env:TEMP\goradio_toh_play_news_$stamp.mp3"
            Copy-Item -Path $ReadyNewsFile -Destination $playNews -Force
        } else {
            $playNews = "$env:TEMP\goradio_toh_play_news_$stamp.wav"
            Speak-FallbackWav -Text $NewsFallbackText -TargetWav $playNews
        }

        $tracks += @{
            file_path = $playNews
            artist    = "NPR News"
            title     = "Hourly News Summary"
            category  = "News"
        }
        $tracks += @{ category = (Get-RandomJingle $jinglePool) }
    }

    # 2. Weather Segment (All Hours)
    $weatherIsFresh = (Test-Path $ReadyWeatherFile) -and ((($now - (Get-Item $ReadyWeatherFile).LastWriteTime).TotalMinutes) -lt $MaxAgeMinutes)
    $playWeather = "$env:TEMP\goradio_toh_play_weather_$stamp.wav"

    if ($weatherIsFresh) {
        Copy-Item -Path $ReadyWeatherFile -Destination $playWeather -Force
    } else {
        Speak-FallbackWav -Text $WeatherFallbackText -TargetWav $playWeather
    }

    $tracks += @{
        file_path = $playWeather
        artist    = $WeatherArtist
        title     = "Current Conditions & 2-Day Forecast"
        category  = "Weather"
    }
    $tracks += @{ category = (Get-RandomJingle $jinglePool) }

    $result = @{
        action = "top"
        tracks = $tracks
    }
    $result | ConvertTo-Json -Depth 4 -Compress
}
catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    '{"action":"append","tracks":[]}'
    exit 1
}
