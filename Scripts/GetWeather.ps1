# GoRadio NOAA Weather Report Script (No API Key Required)
param(
    [double]$Lat = 40.4359,   # Quakertown, PA area
    [double]$Lon = -75.3814,
    [string]$Voice = "VW Julie",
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
            return Invoke-RestMethod -Uri $Uri -Headers $Headers -TimeoutSec 12
        } catch {
            if ($attempt -eq 2) { throw }
            Start-Sleep -Seconds 2
        }
    }
}

try {
    # 1. Resolve NWS gridpoint & nearest observation stations
    $pointData = Invoke-NWS "$baseApi/points/$Lat,$Lon"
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
        $tempF = [math]::Round(($obs.temperature.value * 9 / 5) + 32)
        $desc = if ($obs.textDescription) { " with $($obs.textDescription.ToLower())" } else { "" }
        $currentParts += "Currently at $stationName, it is $tempF degrees$desc."

        if ($null -ne $obs.relativeHumidity.value) {
            $hum = [math]::Round($obs.relativeHumidity.value)
            $currentParts += "Humidity is $hum percent."
        }
        if ($null -ne $obs.windSpeed.value) {
            $windMph = [math]::Round($obs.windSpeed.value * 0.621371)
            if ($windMph -gt 0) {
                $currentParts += "Winds are at $windMph miles per hour."
            }
        }
    }

    # 3. Fetch Next 2 Days Forecast (next 4 periods)
    $fcData = Invoke-NWS $forecastUrl
    $periods = $fcData.properties.periods | Select-Object -First 4

    $forecastParts = @("Here is your local two day forecast.")
    foreach ($p in $periods) {
        $cleanDetail = ($p.detailedForecast -replace '\r?\n', ' ') -replace '\bmph\b', 'miles per hour'
        $forecastParts += "$($p.name): $cleanDetail"
    }

    $fullScript = (@($currentParts + $forecastParts) -join " ").Trim()

    # Phonetic TTS pronunciation fixes
    $fullScript = $fullScript -replace '\bwinds\b', 'winneds'
    $fullScript = $fullScript -replace '\bwind\b', 'winned'

    # 4. Synthesize speech via temp text file
    $tempTxt = "$env:TEMP\goradio_weather.txt"
    [System.IO.File]::WriteAllText($tempTxt, $fullScript, [System.Text.Encoding]::UTF8)

    if (Test-Path $OutWav) { Remove-Item $OutWav -Force }

    if (Test-Path $BalconPath) {
        $proc = Start-Process -FilePath $BalconPath -ArgumentList @("-n", $Voice, "-f", $tempTxt, "-w", $OutWav) -NoNewWindow -PassThru
        if (-not $proc.WaitForExit(15000)) {
            $proc.Kill()
            throw "balcon.exe timed out after 15 seconds"
        }
    } else {
        Add-Type -AssemblyName System.Speech
        $synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
        try { $synth.SelectVoice($Voice) } catch {}
        $synth.SetOutputToWaveFile($OutWav)
        $synth.Speak($fullScript)
        $synth.Dispose()
    }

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
                file_path = $OutWav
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
