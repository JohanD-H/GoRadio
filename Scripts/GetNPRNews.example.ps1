# GoRadio NPR Hourly News Script (Supports prepare / queue / all modes)
param(
    [ValidateSet("all", "prepare", "queue")]
    [string]$Mode = "all",
    [string]$Voice = "....",                # TTS voice for offline fallback message
    [string]$BalconPath = "$PSScriptRoot\..\bin\balcon.exe",
    [string]$FfmpegPath = "$PSScriptRoot\..\bin\ffmpeg.exe",
    [string]$ReadyFile  = "$env:TEMP\goradio_news_ready.mp3",
    [string]$FallbackText = "Sorry, the news could not be retrieved."
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$Headers = @{ "User-Agent" = "GoRadioAutomation/1.0 (contact@localhost)" }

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

function Build-NewsAudio([string]$TargetMp3) {
    $nprHost = "https://" + "feeds." + "npr.org"
    $rssUrl  = "$nprHost/500005/podcast.xml"
    [xml]$rss = Invoke-RestMethod -Uri $rssUrl -Headers $Headers -TimeoutSec 20

    $mp3Url   = ($rss.rss.channel.item | Select-Object -First 1).enclosure.url
    $cleanUrl = ($mp3Url -split '\?')[0]
    if ([string]::IsNullOrWhiteSpace($cleanUrl)) { throw "Could not find NPR MP3 URL in RSS feed." }

    $rawMp3  = "$env:TEMP\goradio_news_raw_$((Get-Date).ToString('yyyyMMdd_HHmmss_fff')).mp3"
    $normMp3 = "$env:TEMP\goradio_news_norm_$((Get-Date).ToString('yyyyMMdd_HHmmss_fff')).mp3"

    try {
        Invoke-WebRequest -Uri $cleanUrl -OutFile $rawMp3 -Headers $Headers -TimeoutSec 30
        if ((Get-Item $rawMp3).Length -lt 307200) { throw "Downloaded NPR MP3 is unexpectedly small." }

        if (Test-Path $FfmpegPath) {
            $ffArgs = @("-loglevel", "error", "-i", $rawMp3, "-af", "loudnorm=I=-16:TP=-1.5:LRA=11", "-ar", "44100", "-b:a", "128k", "-y", $normMp3)
            $proc = Start-Process -FilePath $FfmpegPath -ArgumentList $ffArgs -NoNewWindow -PassThru
            if (-not $proc.WaitForExit(45000)) { $proc.Kill(); throw "ffmpeg loudnorm timed out" }
            Move-Item -Path $normMp3 -Destination $TargetMp3 -Force
        } else {
            Move-Item -Path $rawMp3 -Destination $TargetMp3 -Force
        }
    } finally {
        Remove-Item $rawMp3, $normMp3 -Force -ErrorAction SilentlyContinue
    }
}

try {
    if ($Mode -eq "prepare") {
        try {
            Build-NewsAudio -TargetMp3 $ReadyFile
            '{"action":"append","tracks":[]}'
            exit 0
        } catch {
            Remove-Item $ReadyFile -Force -ErrorAction SilentlyContinue
            [Console]::Error.WriteLine("News prepare failed: $($_.Exception.Message)")
            '{"action":"append","tracks":[]}'
            exit 1
        }
    }

    # Clean up old playback files older than 30 minutes
    Get-ChildItem -Path $env:TEMP -Filter "goradio_news_play_*" -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -lt (Get-Date).AddMinutes(-30) } |
        Remove-Item -Force -ErrorAction SilentlyContinue

    $stamp    = (Get-Date).ToString("yyyyMMdd_HHmmss_fff")
    $playFile = "$env:TEMP\goradio_news_play_$stamp.mp3"

    $hasFreshNews = $false
    if ($Mode -eq "queue") {
        if ((Test-Path $ReadyFile) -and (((Get-Date) - (Get-Item $ReadyFile).LastWriteTime).TotalMinutes -lt 45)) {
            $hasFreshNews = $true
        }
    } else {
        try {
            Build-NewsAudio -TargetMp3 $ReadyFile
            $hasFreshNews = $true
        } catch {}
    }

    if ($hasFreshNews) {
        Copy-Item -Path $ReadyFile -Destination $playFile -Force
    } else {
        $playFile = "$env:TEMP\goradio_news_play_$stamp.wav"
        Speak-TextToWav -Text $FallbackText -TargetWav $playFile
    }

    $result = @{
        action = "top"
        tracks = @(
            @{ category = "Jingle" },
            @{
                file_path = $playFile
                artist    = "NPR News"
                title     = "Hourly News Summary"
                category  = "News"
            },
            @{ category = "Jingle" }
        )
    }
    $result | ConvertTo-Json -Depth 4 -Compress
}
catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    '{"action":"append","tracks":[]}'
    exit 1
}
