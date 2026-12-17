# GoRadio NOAA Weather Report Script (No API Key Required)
param(
    [ValidateSet("all", "prepare", "queue")]
    [string]$Mode = "all",
    [double]$Lat = xx.xxxx,                 # Use maps.google.com, find you location and copy Lat/Lon!
    [double]$Lon = -yy.yyyy,
    [string]$Voice = "....",                # Pick the TTS voice you want
    [string]$BalconPath = "$PSScriptRoot\..\bin\balcon.exe",
    [string]$FfmpegPath = "$PSScriptRoot\..\bin\ffmpeg.exe",
    [string]$ReadyWav = "$env:TEMP\goradio_weather_ready.wav",
    [string]$FallbackText = "Sorry, the weather data was not retrieved."
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$Headers = @{ "User-Agent" = "GoRadioAutomation/1.0 (contact@localhost)" }
$baseApi = "https://" + "api.weather.gov"

function Invoke-NWS($Uri) {
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try {
            return Invoke-RestMethod -Uri $Uri -Headers $Headers -TimeoutSec 25
        } catch {
            if ($attempt -eq 3) { throw }
            Start-Sleep -Seconds 3
        }
    }
}

function Convert-DegreesToCompass([double]$Deg) {
    $dirs = @(
        "North", "North-North-East", "North-East", "East-North-East",
        "East", "East-South-East", "South-East", "South-South-East",
        "South", "South-South-West", "South-West", "West-South-West",
        "West", "West-North-West", "North-West", "North-North-West"
    )
    $idx = [int][math]::Floor((($Deg % 360) + 11.25) / 22.5) % 16
    return $dirs[$idx]
}

function Speak-TextToWav([string]$Text, [string]$TargetWav) {
    $stamp   = (Get-Date).ToString("yyyyMMdd_HHmmss_fff")
    $tempTxt = "$env:TEMP\goradio_weather_$stamp.txt"
    $rawWav  = "$env:TEMP\goradio_weather_raw_$stamp.wav"
    $normWav = "$env:TEMP\goradio_weather_norm_$stamp.wav"
    [System.IO.File]::WriteAllText($tempTxt, $Text, [System.Text.Encoding]::UTF8)

    try {
        if (Test-Path $BalconPath) {
            $proc = Start-Process -FilePath $BalconPath -ArgumentList @("-n", $Voice, "-f", $tempTxt, "-w", $rawWav) -NoNewWindow -PassThru
            if (-not $proc.WaitForExit(30000)) {
                $proc.Kill()
                throw "balcon.exe timed out after 30 seconds"
            }
        } else {
            Add-Type -AssemblyName System.Speech
            $synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
            try { $synth.SelectVoice($Voice) } catch {}
            $synth.SetOutputToWaveFile($rawWav)
            $synth.Speak($Text)
            $synth.Dispose()
        }

        # Normalize loudness to -16 LUFS to match NPR News
        if (Test-Path $FfmpegPath) {
            $ffArgs = @("-loglevel", "error", "-i", $rawWav, "-af", "loudnorm=I=-16:TP=-1.5:LRA=11", "-ar", "44100", "-y", $normWav)
            $proc = Start-Process -FilePath $FfmpegPath -ArgumentList $ffArgs -NoNewWindow -PassThru
            if (-not $proc.WaitForExit(30000)) {
                $proc.Kill()
                throw "ffmpeg loudnorm timed out after 30 seconds"
            }
            Move-Item -Path $normWav -Destination $TargetWav -Force
        } else {
            Move-Item -Path $rawWav -Destination $TargetWav -Force
        }

    } finally {
        Remove-Item $tempTxt, $rawWav, $normWav -Force -ErrorAction SilentlyContinue
    }
}

function Build-WeatherAudio([string]$TargetWav) {
    # 1. Resolve NWS gridpoint & nearest observation stations (cached)
    $pointCache = "$env:TEMP\goradio_nws_point.json"
    if (Test-Path $pointCache) {
        $pointData = Get-Content $pointCache -Raw | ConvertFrom-Json
    } else {
        $pointData = Invoke-NWS "$baseApi/points/$Lat,$Lon"
        $pointData | ConvertTo-Json -Depth 6 -Compress | Set-Content $pointCache -Encoding UTF8
    }
    $forecastUrl = $pointData.properties.forecast
    $stationsUrl = $pointData.properties.observationStations

    # 2. Find nearest station with valid recent temperature data
    $stationsData = Invoke-NWS $stationsUrl
    $stationName = $stationsData.features[0].properties.name
    $obs = $null

    foreach ($feat in ($stationsData.features | Select-Object -First 3)) {
        $sid = $feat.properties.stationIdentifier
        try {
            $recentObs = Invoke-NWS "$baseApi/stations/$sid/observations?limit=5"
            $valid = $recentObs.features | Where-Object { $null -ne $_.properties.temperature.value } | Select-Object -First 1
            if ($null -ne $valid) {
                $obs = $valid.properties
                $stationName = $feat.properties.name
                break
            }
        } catch {}
    }

    $currentParts = @()
    if ($null -ne $obs) {
        $whenText = ""
        if ($obs.timestamp) {
            try {
                $obsLocal = ([datetimeoffset]::Parse($obs.timestamp)).LocalDateTime
                $timeStr = $obsLocal.ToString("h:mm tt")
                if ($obsLocal.Date -ne (Get-Date).Date) {
                    $dateStr = $obsLocal.ToString("MMMM d")
                    $whenText = " on $dateStr at $timeStr"
                } else {
                    $whenText = " at $timeStr"
                }
            } catch {}
        }

        $tempF = [math]::Round(($obs.temperature.value * 9 / 5) + 32)
        $desc = if ($obs.textDescription) { ", current condition is: $($obs.textDescription.ToLower())." } else { "" }
        $currentParts += "Currently, the weather observed at $stationName$whenText is $tempF degrees$desc."

        if ($null -ne $obs.windChill.value) {
            $wcF = [math]::Round(($obs.windChill.value * 9 / 5) + 32)
            if ($wcF -ne $tempF) {
                $currentParts += "Winned chill, it feels like $wcF degrees."
            }
        } elseif ($null -ne $obs.heatIndex.value) {
            $hiF = [math]::Round(($obs.heatIndex.value * 9 / 5) + 32)
            if ($hiF -ne $tempF) {
                $currentParts += "Heat index, it feels like $hiF degrees."
            }
        }

        if ($null -ne $obs.relativeHumidity.value -and $obs.relativeHumidity.value -gt 0) {
            $hum = [math]::Round($obs.relativeHumidity.value)
            $currentParts += "Relative humidity is $hum percent."
        }
        if ($null -ne $obs.dewpoint.value) {
            $dewF = [math]::Round(($obs.dewpoint.value * 9 / 5) + 32)
            $currentParts += "Dewpoint is $dewF degrees."
        }

        $windMph = 0
        if ($null -ne $obs.windSpeed.value -and $obs.windSpeed.value -gt 0) {
            $windMph = [math]::Round($obs.windSpeed.value * 0.621371)
        }
        $gustMph = 0
        if ($null -ne $obs.windGust.value -and $obs.windGust.value -gt 0) {
            $gustMph = [math]::Round($obs.windGust.value * 0.621371)
        }

        if ($windMph -gt 0) {
            $dirText = ""
            if ($null -ne $obs.windDirection.value) {
                $dirText = " from the $(Convert-DegreesToCompass $obs.windDirection.value)"
            }
            $windSentence = "Winds are$dirText at $windMph miles per hour"
            if ($gustMph -gt 0) {
                $windSentence += ", with gusts up to $gustMph miles per hour"
            }
            $currentParts += "$windSentence."
        }

        if ($null -ne $obs.barometricPressure.value -and $obs.barometricPressure.value -gt 0) {
            $inHg = [math]::Round($obs.barometricPressure.value * 0.0002953, 2)
            if ($inHg -gt 0) {
                $currentParts += "Barometric pressure is $inHg inches."
            }
        }

        if ($null -ne $obs.visibility.value -and $obs.visibility.value -gt 0) {
            $visMiles = [math]::Round($obs.visibility.value / 1609.344, 1)
            if ($visMiles -gt 0) {
                $visStr = if ($visMiles -ge 10) { "10" } else { "$visMiles" }
                $unitStr = if ($visStr -eq "1") { "mile" } else { "miles" }
                $currentParts += "Visibility is $visStr $unitStr."
            }
        }
    }

    # 3. Fetch Next 2 Days Forecast
    $fcData = Invoke-NWS $forecastUrl
    $periods = $fcData.properties.periods | Select-Object -First 4

    $forecastParts = @("Two day forecast:")
    foreach ($p in $periods) {
        $cleanDetail = ($p.detailedForecast -replace '\r?\n', ' ') -replace '\bmph\b', 'miles per hour'
        $forecastParts += "$($p.name): $cleanDetail"
    }

    $fullScript = (@($currentParts + $forecastParts) -join " ").Trim()
    $fullScript = $fullScript -replace '\bwinds\b', 'winneds'
    $fullScript = $fullScript -replace '\bwind\b', 'winned'

    Speak-TextToWav -Text $fullScript -TargetWav $TargetWav
}

try {
    if ($Mode -eq "prepare") {
        try {
            Build-WeatherAudio -TargetWav $ReadyWav
            '{"action":"append","tracks":[]}'
            exit 0
        } catch {
            # Remove stale WAV so :00 knows prepare failed and plays the offline fallback message
            Remove-Item $ReadyWav -Force -ErrorAction SilentlyContinue
            [Console]::Error.WriteLine("Prepare failed: $($_.Exception.Message)")
            '{"action":"append","tracks":[]}'
            exit 1
        }
    }

    # Clean up old playback WAVs older than 30 minutes
    Get-ChildItem -Path $env:TEMP -Filter "goradio_weather_play_*.wav" -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -lt (Get-Date).AddMinutes(-30) } |
        Remove-Item -Force -ErrorAction SilentlyContinue

    $playWav = "$env:TEMP\goradio_weather_play_$((Get-Date).ToString('yyyyMMdd_HHmmss_fff')).wav"

    if ($Mode -eq "queue") {
        $hasFreshAudio = $false
        if (Test-Path $ReadyWav) {
            $age = (Get-Date) - (Get-Item $ReadyWav).LastWriteTime
            if ($age.TotalMinutes -lt 45) {
                $hasFreshAudio = $true
            }
        }

        if ($hasFreshAudio) {
            Copy-Item -Path $ReadyWav -Destination $playWav -Force
        } else {
            # :45 prepare failed or was missed -> speak offline fallback locally without hitting the network
            Speak-TextToWav -Text $FallbackText -TargetWav $playWav
        }
    } else {
        # "all" mode (Run Now): try live fetch, fall back to offline apology if network fails
        try {
            Build-WeatherAudio -TargetWav $ReadyWav
            Copy-Item -Path $ReadyWav -Destination $playWav -Force
        } catch {
            Speak-TextToWav -Text $FallbackText -TargetWav $playWav
        }
    }

    # Pick Jingles (include "Halloween Jingle" Oct 1 - Nov 1)
    $now = Get-Date
    $jinglePool = @("Jingle")
    if (($now.Month -eq 10) -or ($now.Month -eq 11 -and $now.Day -eq 1)) {
        $jinglePool += "Halloween Jingle"
    }
    $introJingleCat = $jinglePool | Get-Random
    $outroJingleCat = $jinglePool | Get-Random
    $result = @{
    action = "top"
    tracks = @(
        @{ category = $introJingleCat },
        @{
        file_path = $playWav
        artist    = "NOAA Weather"
        title     = "Current Conditions & 2-Day Forecast"
        category  = "Weather"
        },
        @{ category = $outroJingleCat }
        )
    }
    $result | ConvertTo-Json -Depth 4 -Compress
}
catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    '{"action":"append","tracks":[]}'
    exit 1
}