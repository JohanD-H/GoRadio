@echo off
pushd %~dp0
setlocal EnableExtensions

set cdir=%~dp0
set adir=%cdir%Audio
rem set bdir=%cdir%bin32
set bdir=%cdir%bin64
set pdir=%cdir%Play
set tdir=%cdir%Temp
set ldir=%cdir%Log
set sdir=%cdir%Scripts

set sqlscript=%sdir%\SQLcommand.php

set fart=%bdir%\fart.exe
set fnr=%bdir%\fnr.exe
set tts=%bdir%\balabolka_console.exe
set lame=%bdir%\lame.exe
set ffmpeg=%bdir%\ffmpeg.exe
set mp3gain=%bdir%\mp3gain.exe
set wget=%bdir%\wget.exe
set wget1=wget.exe
set wgetit=%cdir%NewsWeather.cmd wgetit
set sleep=%bdir%\sleep.exe
set id3=%bdir%\id3.exe
set tasklist="C:\Windows\System32\tasklist.exe"
set taskkill="C:\Windows\System32\taskkill.exe"

set vbsscript="C:\Windows\System32\cscript //nologo"
rem set php="C:\wamp64\bin\php\php5.6.34\php.exe"
set php="C:\php\php.exe"

set scriptendwait=5000

set log=%ldir%\%~n0.log

:start
if exist %log%    Del /Q %log%

echo Checking arguments...
if "%~1" NEQ "" goto sqlcmd
echo ""
echo Sorry, first argument must be new or weather, second argument may be weather if
echo first argument is news, third argument can be gas if second argument is weather!
echo Don't use any other options as they are internal use only!
echo ""
pause
goto endit

:sqlcmd
echo ...

rem ==============================================================================

:php
rem echo Executing: %phpscript% %sqlscript% %*
%php% %sqlscript% %*
goto endit

rem ==============================================================================

:endit
echo Done!
%sleep% %scriptendwait%
endlocal
popd
