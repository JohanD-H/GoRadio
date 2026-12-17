# GoRadio Open-Meteo Weather Report Script (No API Key Required)
param(
    [ValidateSet("all", "prepare", "queue")]
    [string]$Mode = "all",
    [double]$Lat = xx.xxxx,                 # Replace with your Latitude
    [double]$Lon = -yy.yyyy,                # Replace with your Longitude
    [string]$Voice = "....",                # Pick the TTS voice you want
    [string]$BalconPath = "$PSScriptRoot\..\bin\balcon.exe",
    [string]$ReadyWav = "$env:TEMP\goradio_weather_ready.wav",
    [string]$FallbackText = "Sorry, the weather data was not retrieved."
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

function Invoke-OpenMeteo($Uri) {
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try {
            return Invoke-RestMethod -Uri $Uri -TimeoutSec 25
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

function Get-WmoDescription([int]$Code) {
    switch ($Code) {
        0  { return "clear skies" }
        1  { return "mainly clear skies" }
        2  { return "partly cloudy" }
        3  { return "overcast" }
        45 { return "foggy" }
        48 { return "depositing rime fog" }
        51 { return "light drizzle" }
        53 { return "moderate drizzle" }
        55 { return "dense drizzle" }
        56 { return "light freezing drizzle" }
        57 { return "dense freezing drizzle" }
        61 { return "slight rain" }
        63 { return "moderate rain" }
        65 { return "heavy rain" }
        66 { return "light freezing rain" }
        67 { return "heavy freezing rain" }
        71 { return "slight snowfall" }
        73 { return "moderate snowfall" }
        75 { return "heavy snowfall" }
        77 { return "snow grains" }
        80 { return "slight rain showers" }
        81 { return "moderate rain showers" }
        82 { return "violent rain showers" }
        85 { return "slight snow showers" }
        86 { return "heavy snow showers" }
        95 { return "a thunderstorm" }
        96 { return "a thunderstorm with slight hail" }
        99 { return "a thunderstorm with heavy hail" }
        default { return "mixed conditions" }
    }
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
    # 1. Fetch Current Conditions, Hourly (for dewpoint & visibility), and 2-Day Daily Forecast
    $currentVars = "temperature_2m,relative_humidity_2m,apparent_temperature,weather_code,pressure_msl,wind_speed_10m,wind_direction_10m,wind_gusts_10m"
    $hourlyVars  = "dew_point_2m,visibility"
    $dailyVars   = "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,wind_speed_10m_max,wind_direction_10m_dominant"

    $baseHost = "https://" + "open-meteo.com"
    $endpoint = "/v1/forecast"
    $coords   = "?latitude=$Lat" + "&longitude=$Lon"

    $apiUrl = "$baseHost$endpoint$coords" +
              "&current=$currentVars" +
              "&hourly=$hourlyVars" +
              "&daily=$dailyVars" +
              "&temperature_unit=fahrenheit&wind_speed_unit=mph&precipitation_unit=inch" +
              "&timezone=auto&forecast_days=2&forecast_hours=1"

    $data = Invoke-OpenMeteo $apiUrl
    $cur  = $data.current

    # 2. Build Current Conditions Script
    $currentParts = @()
    if ($null -ne $cur) {
        $whenText = ""
        if ($cur.time) {
            try {
                $obsLocal = [datetime]::Parse($cur.time)
                $timeStr  = $obsLocal.ToString("h:mm tt")
                $whenText = " as of $timeStr"
            } catch {}
        }

        $tempF   = [math]::Round($cur.temperature_2m)
        $descStr = Get-WmoDescription ([int]$cur.weather_code)
        $currentParts += "Currently$whenText, the temperature is $tempF degrees with $descStr."

        if ($null -ne $cur.apparent_temperature) {
            $feelsF = [math]::Round($cur.apparent_temperature)
            if ($feelsF -ne $tempF) {
                $currentParts += "It feels like $feelsF degrees."
            }
        }

        if ($null -ne $cur.relative_humidity_2m -and $cur.relative_humidity_2m -gt 0) {
            $hum = [math]::Round($cur.relative_humidity_2m)
            $currentParts += "Relative humidity is $hum percent."
        }
        if ($null -ne $data.hourly.dew_point_2m -and $data.hourly.dew_point_2m.Count -gt 0) {
            $dewF = [math]::Round($data.hourly.dew_point_2m[0])
            $currentParts += "Dewpoint is $dewF degrees."
        }

        $windMph = if ($null -ne $cur.wind_speed_10m) { [math]::Round($cur.wind_speed_10m) } else { 0 }
        $gustMph = if ($null -ne $cur.wind_gusts_10m) { [math]::Round($cur.wind_gusts_10m) } else { 0 }

        if ($windMph -gt 0) {
            $dirText = ""
            if ($null -ne $cur.wind_direction_10m) {
                $dirText = " from the $(Convert-DegreesToCompass $cur.wind_direction_10m)"
            }
            $windSentence = "Winds are$dirText at $windMph miles per hour"
            if ($gustMph -gt $windMph) {
                $windSentence += ", with gusts up to $gustMph miles per hour"
            }
            $currentParts += "$windSentence."
        }

        if ($null -ne $cur.pressure_msl -and $cur.pressure_msl -gt 0) {
            $inHg = [math]::Round($cur.pressure_msl * 0.02953, 2)
            if ($inHg -gt 0) {
                $currentParts += "Barometric pressure is $inHg inches."
            }
        }

        if ($null -ne $data.hourly.visibility -and $data.hourly.visibility.Count -gt 0) {
            $visMeters = $data.hourly.visibility[0]
            if ($null -ne $visMeters -and $visMeters -gt 0) {
                $visMiles = [math]::Round($visMeters / 1609.344, 1)
                if ($visMiles -gt 0) {
                    $visStr  = if ($visMiles -ge 10) { "10" } else { "$visMiles" }
                    $unitStr = if ($visStr -eq "1") { "mile" } else { "miles" }
                    $currentParts += "Visibility is $visStr $unitStr."
                }
            }
        }
    }

    # 3. Build 2-Day Forecast Script
    $forecastParts = @("Two day forecast:")
    $daily = $data.daily
    for ($i = 0; $i -lt $daily.time.Count; $i++) {
        $dayLabel = if ($i -eq 0) {
            "Today"
        } elseif ($i -eq 1) {
            "Tomorrow"
        } else {
            ([datetime]::Parse($daily.time[$i])).ToString("dddd")
        }

        $condDesc  = Get-WmoDescription ([int]$daily.weather_code[$i])
        $highF     = [math]::Round($daily.temperature_2m_max[$i])
        $lowF      = [math]::Round($daily.temperature_2m_min[$i])
        $precipPct = $daily.precipitation_probability_max[$i]
        $maxWind   = [math]::Round($daily.wind_speed_10m_max[$i])
        $windDir   = Convert-DegreesToCompass $daily.wind_direction_10m_dominant[$i]

        $dayText = "$dayLabel, expect $condDesc with a high near $highF and a low around $lowF."
        if ($null -ne $precipPct -and $precipPct -ge 20) {
            $dayText += " Chance of precipitation is $precipPct percent."
        }
        if ($maxWind -gt 0) {
            $dayText += " Winds from the $windDir up to $maxWind miles per hour."
        }
        $forecastParts += $dayText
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
            Speak-TextToWav -Text $FallbackText -TargetWav $playWav
        }
    } else {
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
                artist    = "Open-Meteo Weather"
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
