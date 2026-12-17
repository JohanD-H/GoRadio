# GoRadio Dedicated Urgent NOAA Weather Alerts Script (Runs every 5 minutes; announces each new alert once)
param(
    [double]$Lat = xx.xxxx,                 # Use maps.google.com, find you location and copy Lat/Lon!
    [double]$Lon = -yy.yyyy,
    [string]$Voice = "....",                # Pick the TTS voice you want
    [string]$BalconPath = "$PSScriptRoot\..\bin\balcon.exe",
    [string]$FfmpegPath = "$PSScriptRoot\..\bin\ffmpeg.exe",
    [string]$StateFile = "$env:TEMP\goradio_seen_alerts.json"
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
    # 1. Load previously announced alert IDs (purge expired entries)
    $seenAlerts = @{}
    if (Test-Path $StateFile) {
        try {
            $rawState = Get-Content $StateFile -Raw | ConvertFrom-Json
            $nowUtc = (Get-Date).ToUniversalTime()
            foreach ($prop in $rawState.PSObject.Properties) {
                $exp = [datetimeoffset]::Parse($prop.Value).UtcDateTime
                if ($exp -gt $nowUtc) {
                    $seenAlerts[$prop.Name] = $prop.Value
                }
            }
        } catch {}
    }

    # 2. Query NOAA active alerts for exact Lat/Lon
    $alertsData = Invoke-NWS "$baseApi/alerts/active?point=$Lat,$Lon"
    $newAlertParts = @()
    $stateChanged = $false

    foreach ($feat in $alertsData.features) {
        $id = $feat.id
        $props = $feat.properties
        if (-not $id -or $props.status -ne "Actual") { continue }

        # Skip if already announced
        if ($seenAlerts.ContainsKey($id)) { continue }

        # Record alert ID with its expiration timestamp
        $expiresStr = if ($props.expires) { $props.expires } else { (Get-Date).AddHours(6).ToString("o") }
        $seenAlerts[$id] = $expiresStr
        $stateChanged = $true

        $headline = if ($props.headline) { $props.headline } else { $props.event }
        $headline = ($headline -replace '\r?\n', ' ') `
            -replace '\bEST\b', 'Eastern Standard Time' `
            -replace '\bEDT\b', 'Eastern Daylight Time' `
            -replace '\bmph\b', 'miles per hour'

        $sentence = "Urgent Weather Alert: $headline."
        if ($props.instruction) {
            $cleanInstr = ($props.instruction -replace '\r?\n', ' ') -replace '\s+', ' '
            $sentence += " $($cleanInstr.Trim())"
        }
        $newAlertParts += $sentence
    }

    if ($stateChanged) {
        $seenAlerts | ConvertTo-Json -Compress | Set-Content $StateFile -Encoding UTF8
    }

    # 3. If no new alerts were issued, exit quietly without queuing anything
    if ($newAlertParts.Count -eq 0) {
        '{"action":"append","tracks":[]}'
        exit 0
    }

    $fullScript = ($newAlertParts -join " ").Trim()
    $fullScript = $fullScript -replace '\bwinds\b', 'winneds'
    $fullScript = $fullScript -replace '\bwind\b', 'winned'

    # 4. Synthesize speech into a unique timestamped WAV
    Get-ChildItem -Path $env:TEMP -Filter "goradio_alert_*.wav" -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -lt (Get-Date).AddMinutes(-30) } |
        Remove-Item -Force -ErrorAction SilentlyContinue

    $stamp = (Get-Date).ToString("yyyyMMdd_HHmmss_fff")
    $tempTxt = "$env:TEMP\goradio_alert_$stamp.txt"
    $runWav = "$env:TEMP\goradio_alert_$stamp.wav"
    [System.IO.File]::WriteAllText($tempTxt, $fullScript, [System.Text.Encoding]::UTF8)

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

    # 5. Queue Jingle -> Urgent Weather Alert at the top of GoRadio
    $result = @{
        action = "top"
        tracks = @(
            @{ category = "Jingle" },
            @{
                file_path = $runWav
                artist    = "NOAA Weather Alert"
                title     = "Active Weather Warning / Advisory"
                category  = "Weather"
            }
        )
    }
    $result | ConvertTo-Json -Depth 4 -Compress
}
catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    '{"action":"append","tracks":[]}'
    exit 1
}
