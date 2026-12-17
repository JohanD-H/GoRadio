# GoRadio NOAA Weather Report Script (No API Key Required)
param(
    [double]$Lat = xx.xxxx,                 # Use maps.google.com, find you location and copy Lat/Lon!
    [double]$Lon = -yy.yyyy,
    [string]$Voice = "....",                # Pick the TTS voice you want
    [string]$BalconPath = "$PSScriptRoot\..\bin\balcon.exe",
    [string]$OutWav = "$env:TEMP\goradio_weather.wav"
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$Headers = @{ "User-Agent" = "GoRadioAutomation/1.0 (contact@localhost)" }
$baseApi = "https://" + "api.weather.gov"

function Invoke-NWS($Uri) {
    for ($attempt = 1; $attempt -le 2; $attempt++) {
        try {
            return Invoke-RestMethod -Uri $Uri -Headers $Headers -TimeoutSec 35
        } catch {
            if ($attempt -eq 2) { throw }
            Start-Sleep -Seconds 2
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

try {
    # 0. Check for Active NOAA Weather Alerts/Warnings at Lat/Lon
    if (1 -eq 2) {
        $alertParts = @()
        try {
            $alertsData = Invoke-NWS "$baseApi/alerts/active?point=$Lat,$Lon"
            $seenEvents = @{}
            foreach ($feat in $alertsData.features) {
                $props = $feat.properties
                if ($props.status -eq "Actual" -and $props.event -and -not $seenEvents.ContainsKey($props.event)) {
                    $seenEvents[$props.event] = $true
                    $headline = if ($props.headline) { $props.headline } else { $props.event }
                    # Clean NWS timestamps/abbreviations for smoother TTS reading
                    $headline = ($headline -replace '\r?\n', ' ') -replace '\bEST\b', 'Eastern Standard Time' -replace '\bEDT\b', 'Eastern Daylight Time'
                    $alertParts += "Weather Alert: $headline."
                }
            }
        } catch {}
    }

    # 1. Resolve NWS gridpoint & nearest observation stations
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
        # Observation Timestamp (include Month + Day only if not today)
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

        # Temperature & Sky Condition
        $tempF = [math]::Round(($obs.temperature.value * 9 / 5) + 32)
        $desc = if ($obs.textDescription) { ", current condition is: $($obs.textDescription.ToLower())." } else { "" }
        $currentParts += "Currently, the weather observed at $stationName$whenText is $tempF degrees$desc."

        # Feels-Like: Wind Chill or Heat Index (only populated by NWS when applicable)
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

        # Relative Humidity & Dewpoint
        if ($null -ne $obs.relativeHumidity.value -and $obs.relativeHumidity.value -gt 0) {
            $hum = [math]::Round($obs.relativeHumidity.value)
            $currentParts += "Relative humidity is $hum percent."
        }
        if ($null -ne $obs.dewpoint.value) {
            $dewF = [math]::Round(($obs.dewpoint.value * 9 / 5) + 32)
            $currentParts += "Dewpoint is $dewF degrees."
        }

        # Wind Direction, Speed, and Gusts (skip if 0/null)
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

        # Barometric Pressure (Pascals -> inHg)
        if ($null -ne $obs.barometricPressure.value -and $obs.barometricPressure.value -gt 0) {
            $inHg = [math]::Round($obs.barometricPressure.value * 0.0002953, 2)
            if ($inHg -gt 0) {
                $currentParts += "Barometric pressure is $inHg inches."
            }
        }

        # Visibility (Meters -> Miles)
        if ($null -ne $obs.visibility.value -and $obs.visibility.value -gt 0) {
            $visMiles = [math]::Round($obs.visibility.value / 1609.344, 1)
            if ($visMiles -gt 0) {
                $visStr = if ($visMiles -ge 10) { "10" } else { "$visMiles" }
                $unitStr = if ($visStr -eq "1") { "mile" } else { "miles" }
                $currentParts += "Visibility is $visStr $unitStr."
            }
        }
    }

    # 3. Fetch Next 2 Days Forecast (next 4 periods)
    $fcData = Invoke-NWS $forecastUrl
    $periods = $fcData.properties.periods | Select-Object -First 4

    $forecastParts = @("Two day forecast:")
    foreach ($p in $periods) {
        $cleanDetail = ($p.detailedForecast -replace '\r?\n', ' ') -replace '\bmph\b', 'miles per hour'
        $forecastParts += "$($p.name): $cleanDetail"
    }

    # $fullScript = (@($currentParts + $forecastParts) -join " ").Trim()
    $fullScript = (@($alertParts + $currentParts + $forecastParts) -join " ").Trim()

    # Phonetic TTS pronunciation fixes for SAPI5 voices
    $fullScript = $fullScript -replace '\bwinds\b', 'winneds'
    $fullScript = $fullScript -replace '\bwind\b', 'winned'

    # 4. Synthesize speech via temp text file into a unique timestamped WAV (never collides with active ffplay)
    $stamp = (Get-Date).ToString("yyyyMMdd_HHmmss_fff")
    $tempTxt = "$env:TEMP\goradio_weather_$stamp.txt"
    $runWav = "$env:TEMP\goradio_weather_$stamp.wav"
    [System.IO.File]::WriteAllText($tempTxt, $fullScript, [System.Text.Encoding]::UTF8)

    # Clean up old weather WAVs older than 30 minutes
    Get-ChildItem -Path $env:TEMP -Filter "goradio_weather_*.wav" -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -lt (Get-Date).AddMinutes(-30) } |
        Remove-Item -Force -ErrorAction SilentlyContinue

    $stamp = (Get-Date).ToString("yyyyMMdd_HHmmss_fff")
    $runWav = "$env:TEMP\goradio_weather_$stamp.wav"

    if (Test-Path $BalconPath) {
        $proc = Start-Process -FilePath $BalconPath -ArgumentList @("-n", $Voice, "-f", $tempTxt, "-w", $runWav) -NoNewWindow -PassThru
        if (-not $proc.WaitForExit(30000)) {
            $proc.Kill()
            throw "balcon.exe timed out after 30 seconds"
        }
    } else {
        Add-Type -AssemblyName System.Speech
        $synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
        try { $synth.SelectVoice($Voice) } catch {}
        $synth.SetOutputToWaveFile($runWav)
        $synth.Speak($fullScript)
        $synth.Dispose()
    }
    Remove-Item $tempTxt -Force -ErrorAction SilentlyContinue

    # 5. Pick Jingles (include "Halloween Jingle" Oct 1 - Nov 1)
    $now = Get-Date
    $jinglePool = @("Jingle")
    if (($now.Month -eq 10) -or ($now.Month -eq 11 -and $now.Day -eq 1)) {
        $jinglePool += "Halloween Jingle"
    }
    $introJingleCat = $jinglePool | Get-Random
    $outroJingleCat = $jinglePool | Get-Random

    # 6. Return GoRadio JSON payload
    $result = @{
        action = "top"
        tracks = @(
            @{ category = $introJingleCat },
            @{
                file_path = $runWav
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
