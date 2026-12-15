@echo off
pushd %~dp0
setlocal EnableExtensions

set cdir=%~dp0
set wdir=D:\
set adir=%cdir%Audio
set bdir32=%cdir%bin32
set bdir64=%cdir%bin64
if not defined ProgramFiles(x86) (
  echo This is a 32-bit operating system
  set bdir=%bdir32%
) else (
  echo This is a 64-bit operating system
  set bdir=%bdir64%
)
set pdir=%cdir%Play

setlocal EnableDelayedExpansion
set tdir=%wdir%Temp

if not exist %tdir% (
  set tdir=%cdir%Temp
  if not exist !tdir! (
    echo ******************** E R R O R ********************
    echo ** Cannot find temp directory!!                  **
    echo ******************** E R R O R ********************
    goto endit 
  )
)
echo Temp directory: %tdir%

set ldir=%wdir%Logs
if not exist %ldir% (
  set ldir=%cdir%Log
  if not exist !ldir! (
    echo ******************** E R R O R ********************
    echo ** Cannot find log directory!!                   **
    echo ******************** E R R O R ********************
    goto endit 
  )
)
echo Log directory: %ldir%

setlocal DisableDelayedExpansion

set sdir=%cdir%Scripts
set wamp=C:\wamp64\www

rem The voa_url below was the most reliable way to get the voa news
rem As of 2019/6/10 does not work, even when it works it is an old file!
set voa_url=https://www.voanews.com/mp3/voa/english/nnow/NNOW_HEADLINES.mp3

rem BBC World News
set bbc_url=https://www.bbc.co.uk/programmes/p002vsmz/episodes/player

rem This is only 30 seconds of news, but better that norhing I guess
set fsn_url=http://www.fsnradionews.com/FSNNews/FSNHeadlines.mp3

rem The npr_url below works, but not sure if it is the latest news - in the news section we get the latest news npr_url via screen scraping the npr web page!
set npr_url=http://pd.npr.org/anon.npr-mp3/npr/news/newscast.mp3

rem The below has worked sometime or another, but these now all fail!
rem set voa_url=http://pd.npr.org/anon.npr-mp3/npr/news/newscast.mp3
rem set nurl=https://www.voanews.com/voa-newscasts#
rem set nurl=https://www.voanews.com/episode/voa-newscasts-3884096
rem set voa_url=https://www.voanews.com/media/2210956/embed
rem set voa_url=https://voamedia.voanews.com/pd/p/2446332/sp/244633200/serveFlavor/entryId/1_a5hrqbln/v/1/ev/1/flavorId/1_d1bu96sx/fileName/VOA_Newscasts_(VOA_MP3_128Kbps).mp3/name/a.mp3
rem set fname=%year%%month%%day%-%hrs%0000-VEN060-program.mp3
rem set url=http://av.voanews.com/clips/VEN/%year%/%month%/%day%/%fname%?download=1
rem They did convert to https://av.voanews.com/clips/VEN/2017/06/17/20170617-230000-VEN060-program.mp3?download=1
rem But this still seems to regularly fail!
rem They still also use https://av.voanews.com/clips/VEN/2017/06/17/20170617-230000-VEN119-program.mp3?download=1
rem but it seems that even this is running one hour behind!
rem set url=http://av.voanews.com/clips/VEN/%year%/%month%/%day%/%fname%
rem set url=https://av.voanews.com/clips/VEN/%year%/%month%/%day%/%fname%

set googledns=8.8.8.8
set nwav=%tdir%\voa-headline-news.wav
set ntemp=%tdir%\voa-headline-temp.mp3
set ntemp1=%tdir%\voa-headline-temp-1.mp3
rem set mp3temp=%tdir%\npr-headline-url.txt
set nprtemp=%tdir%\npr-headline-url.txt
set bbctemp=%tdir%\bbc-headline-url.txt
set gastxt=%tdir%\gas-price-temp.txt
set gaswav=%tdir%\gas-price-temp.wav
set gasmp3=%tdir%\gas-price-temp.mp3
set gassrt=%tdir%\gas-price-sorted.txt
set wwwtxt=%wamp%\gas-price-temp.txt
set wwstxt=gas-price-temp.txt
set mystamp=%tdir%\mystamp-temp.txt

rem set wtext=%cdir%weather.txt
set wtemp=%tdir%\noaa-weather-temp.txt
set wwtemp=%tdir%\weather-temp.wav
set wmtemp=%tdir%\weather-temp.mp3

set wmp3=%pdir%\play-weather.mp3
set wmp3a=%pdir%\local-weather.mp3
set nwmp3=%pdir%\news-weather.mp3
set nmp3=%pdir%\headline-news.mp3
set nwgmp3=%pdir%\news-weather-gas.mp3
set gmp3=%pdir%\current-gas-price.mp3
set wgmp3=%pdir%\weather-gas.mp3

set jingle1=%adir%\Jingle1.mp3
set jingle2=%adir%\Jingle2.mp3
set jingle3=%adir%\Jingle3.mp3
set jingleL=%adir%\Long-Jingle.mp3

set rdjscript=%sdir%\rdjqueue.php
rem set utcscript=%sdir%\utc.vbs
set utcscript=%sdir%\utc.php
set weatherscript=%sdir%\noaa-weather.php
set gasscript=%sdir%\gas.php
set nprscript=%sdir%\npr-news.php
set bbcscript=%sdir%\bbc-news.php

echo ******************** I N F O ********************
set sigcheck=%bdir%\sigcheck.exe
if not exist %sigcheck% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %sigcheck%, make sure sigcheck is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  rem echo Using: %sigcheck% version:&%sigcheck% -accepteula -nobanner -n %sigcheck%
  <nul set /p "=Using: %sigcheck%, version: " & %sigcheck% -accepteula -nobanner -n %sigcheck%
)

set fart=%bdir%\fart.exe
if not exist %fart% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %fart%, make sure fart.exe is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %fart%, version: " & %sigcheck% -accepteula -nobanner -n %fart% 
)

set fnr=%bdir%\fnr.exe
if not exist %fnr% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %fnr%, make sure fnr.exe is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %fnr%, version: " & %sigcheck% -accepteula -nobanner -n %fnr% 
)

set tts=%bdir%\balabolka_console.exe
if not exist %tts% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %tts%, make sure balabolka_console is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %tts%, version: " & %sigcheck% -accepteula -nobanner -n %tts% 
)

set lame=%bdir%\lame.exe
if not exist %lame% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %lame%, make sure lame is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %lame%, version: " & %sigcheck% -accepteula -nobanner -n %lame% 
)

set ffmpeg=%bdir%\ffmpeg.exe
if not exist %ffmpeg% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %ffmpeg%, make sure ffmpeg is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %ffmpeg%, version: " & %sigcheck% -accepteula -nobanner -n %ffmpeg% 
)

set mp3gain=%bdir%\mp3gain.exe
if not exist %mp3gain% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %mp3gain%, make sure mp3gain is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %mp3gain%, version: " & %sigcheck% -accepteula -nobanner -n %mp3gain% 
)

set wget=%bdir%\wget.exe
if not exist %wget% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %wget%, make sure wget is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %wget%, version: " & %sigcheck% -accepteula -nobanner -n %wget% 
)

set wget1=wget.exe
set wgetit=%cdir%NewsWeather.cmd wgetit
set sleep=%bdir%\sleep.exe
if not exist %sleep% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %sleep%, make sure sleep is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %sleep%, version: " & %sigcheck% -accepteula -nobanner -n %sleep% 
)

set id3=%bdir%\id3.exe
if not exist %id3% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %id3%, make sure id3 is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %id3%, version: " & %sigcheck% -accepteula -nobanner -n %id3% 
)

set csort=%bdir%\cmsort.exe
if not exist %csort% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %csort%, make sure CMsort is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %csort%, version: " & %sigcheck% -accepteula -nobanner -n %csort% 
)

set tasklist="C:\Windows\System32\tasklist.exe"
if not exist %tasklist% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %tasklist%, make sure tasklist is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %tasklist%, version: " & %sigcheck% -accepteula -nobanner -n %tasklist% 
)

set taskkill="C:\Windows\System32\taskkill.exe"
if not exist %taskkill% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %taskkill%, make sure taskkill is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %taskkill%, version: " & %sigcheck% -accepteula -nobanner -n %taskkill% 
)

set vbsexe="C:\Windows\System32\cscript.exe"
set vbs="%vbsexe% //nologo"
if not exist %vbsexe% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %vbsexe%, make sure VBscript is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %vbsexe%, version: " & %sigcheck% -accepteula -nobanner -n %vbsexe% 
)

rem set php="C:\wamp64\bin\php\php5.6.34\php.exe"
set php="C:\php\php.exe"
if not exist %php% (
  echo ******************** E R R O R ********************
  echo ** Cannot find %php%, make sure PHP is installed!! **
  echo ******************** E R R O R ********************
  goto endit
) else (
  <nul set /p "=Using: %php%, version: " & %sigcheck% -accepteula -nobanner -n %php% 
)
echo ******************** I N F O ********************

set ntitle="Headline News"
set nartist=VOA
set wtitle="Local Weather"
set wartist="Weather Watcher Live"
set wtitlea=News
set wartista=Weather
set wgtitle="Weather-Gas"
set wgartist=GasBuddy
set ctitle="News-Weather"
set cartist=News
set ctitlea="News-Weather-Gas"
set cartista=News
set gtitle="Gas-Price"
set gartist="GasBuddy"
set genre=Vocal
set voice="VW Julie"
set woops="Oops, you will have to look out the window, because I found no weather information!"
set noops="Oops, the good news is, I found no news!"
set goops="Oops, the gas prices seem to have dissapeared!"

set ffmpeglvl=0
set silencetime=2000
set scriptendwait=10000
set scriptloopwait=10000
set ar=44100
set ab=128000
set maxicnt=25
set maxjcnt=2
set wgettype=dot
rem set wgettype=bar
set mp3gain_switches=/r /p /f /s a /k /c
set sort_switches=/v=$2C,$00 /b /cv=3,1,0 /nv=5,1,0 /cv=1,1,0 /h=2
set fnr_switches=--cl

rem set tme= 7:50:01
rem set tme= 8:00:01

rem set logdt=%tme:~0,2%-%tme:~3,2%
set logdt=%time:~0,2%-%time:~3,2%
set logdt=%logdt: =0%
echo logdt=%logdt%
set log=%ldir%\%~n0_%logdt%.log
rem set loga=%ldir%\%~n0_fnr_a.log
rem set logb=%ldir%\%~n0_fnr_b.log
set logw=%ldir%\%~n0_%logdt%_wgetit.log
set logp=%ldir%\%~n0_%logdt%_php.log

:start
rem if exist %loga%    Del /Q %loga%
rem if exist %logb%    Del /Q %logb%

echo ...
echo Starting %~n0 ...
echo Aruments found: %*
echo %date% - %time%
echo Checking arguments
if "%~1" EQU "wgetit" goto wgetit
if "%~1" EQU "php" goto php
if "%~1" EQU "phpit" goto php

echo Logfile: %log%
if exist %log%     Del /Q %log%
echo ... >> %log%
echo Starting %~n0 ... >> %log%
echo Arguments found: %* >> %log%
echo %date% - %time% >> %log%

echo ******************** I N F O ********************
echo *** Using log directory: %ldir% ***
echo *** Using log directory: %ldir% *** >> %log%
echo *** Using temp directory: %tdir% ***
echo *** Using temp directory: %tdir% *** >> %log%
echo *** Using binary directory: %bdir% ***
echo *** Using binary directory: %bdir% *** >> %log%
echo *** Using play directory: %pdir% ***
echo *** Using play directory: %pdir% *** >> %log%
echo ******************** I N F O ********************

:validate_connection
set /a count=0
:ping_loop
set /a count+=1
echo Validating internet connection via IP: %googledns%
echo Validating internet connection via IP: %googledns% >> %log%
rem Ping once, and use 'find' to verify a real response (TTL)
rem ping %googledns% -n 1 -w 10000 | find "TTL=" >nul
rem Powershell version 7.0 and greater:  powershell -Command "if(Test-Connection -TargetName 8.8.8.8 -Quiet -Count 1){exit 0}else{exit 1}"
rem Powershell version 5.0 and lower:    powershell -Command "if(Test-Connection -ComputerName 8.8.8.8 -Quiet -Count 1){exit 0}else{exit 1}"
rem Powershell all versions (universal): powershell -Command "if(Test-Connection 8.8.8.8 -Quiet -Count 1){exit 0}else{exit 1}"
rem Powershell version command:          powershell -Command "$PSVersionTable.PSVersion"
ping %googledns% -n 1 -w 10000 >> %log%
if %errorlevel% == 0 (
  echo SUCCESS: Internet connection validated.
  echo SUCCESS: Internet connection validated. >> %log%
  goto ping_success
)
if %count% LSS 3 (
  echo No internet connection for IP: %googledns%, retrying...
  echo No internet connection for IP: %googledns%, retrying... >> %log%
  goto ping_loop
)
echo No internet connection for IP: %googledns%
echo No internet connection for IP: %googledns% >> %log%
goto endit

:ping_success
if "%~1" EQU "news" goto news
if "%~1" EQU "weather" goto weather
if "%~1" EQU "gas" goto gas
echo ...
echo Sorry, first argument must be news, weather or gas, second argument may be weather or gas
echo if first argument is news. Third argument can be gas if first argument is news and second 
echo argument is weather. Don't use any other options as they are internal use only!
echo Sorry, first argument must be news, weather or gas, second argument may be weather or gas >> %log%
echo if first argument is news. Third argument can be gas if first argument is news and second >> %log% 
echo argument is weather. Don't use any other options as they are internal use only! >> %log%
echo ...
pause
goto endit

:news
echo ...
echo ... >> %log%
echo News...
echo News... >> %log%
echo %time%
echo %time% >> %log%
echo Finding UTC date and time...
echo Finding UTC date and time... >> %log%
rem FOR /F "tokens=* USEBACKQ" %%F IN (`%vbs% %utcscript%`) DO (
FOR /F "tokens=* USEBACKQ" %%F IN (`%php% %utcscript%`) DO (
   SET var=%%F
)
for /f "tokens=1" %%a IN ("%var%") DO set year=%%a
for /f "tokens=2" %%a IN ("%var%") DO set month=%%a
for /f "tokens=3" %%a IN ("%var%") DO set day=%%a
for /f "tokens=4" %%a IN ("%var%") DO set hrs=%%a
for /f "tokens=5" %%a IN ("%var%") DO set mins=%%a
for /f "tokens=6" %%a IN ("%var%") DO set secs=%%a
rem for /f "tokens=7" %%a IN ("%var%") DO set offset=%%a

rem Screen scrape the npr website for the npr_url to the latest news file
if exist %nprtemp% Del /Q %nprtemp%
echo Running %php%, script %nprscript%
echo using %nprtemp%, %tdir%, and %ldir%
echo Running %php%, script %nprscript% >> %log%
echo using %nprtemp%, %tdir%, and %ldir% >> %log%
%php% %nprscript% %nprtemp% %tdir% %ldir%
if exist %nprtemp% set /p npr_url=<%nprtemp%

rem Screen scrape the bbc website for the bbc_url to the latest news file
rem echo bbctemp=%bbctemp%
if exist %bbctemp% Del /Q %bbctemp% %tdir%  
echo Running %php%, script %bbcscript%
echo using %bbctemp%, %tdir%, and %ldir%
echo Running %php%, script %bbcscript% >> %log%
echo using %bbctemp%, %tdir%, and %ldir% >> %log%
%php% %bbcscript% %bbctemp% %tdir% %ldir%
if exist %bbctemp% set /p bbc_url=<%bbctemp%

if exist %logw%    Del /Q %logw%
echo Go get the headline news file from: %npr_url%
echo or get the headline news file from: %bbc_url%
echo or get the headline news file from: %voa_url%
echo or get the headline news file from: %fsn_url%
echo Go get the headline news file from: %npr_url% >> %log%
echo or get the headline news file from: %bbc_url% >> %log%
echo or get the headline news file from: %voa_url% >> %log%
echo or get the headline news file from: %fsn_url% >> %log%

rem i is used further below, in the again loop!
set /a i=0
rem set /a j=0
echo Starting %wgetit% using:
echo %ntemp%
echo %npr_url%
echo %bbc_url%
echo %voa_url%
echo %fsn_url%
echo Starting %wgetit% using: >> %log%
echo %ntemp% >> %log%
echo %npr_url% >> %log%
echo %bbc_url% >> %log%
echo %voa_url% >> %log%
echo %fsn_url% >> %log%
start %wgetit% %ntemp% %npr_url% %bbc_url% %voa_url% %fsn_url%
%sleep% %scriptendwait%

:again
echo Checking using %tasklist%
echo Checking using %tasklist% >> %log%
%tasklist% /fi "imagename eq %wget1%" | find ":"
if errorlevel 1 (
  set /a i=i+1
  if %i% geq %maxicnt% goto done 
  echo %wget% is active! [%i%]
  echo %wget% is active! [%i%] >> %log%
  %sleep% %scriptloopwait%
  goto again
) else (
  echo %wget% is finished! [%i%]
  echo %wget% is finished! [%i%] >> %log%
  %sleep% %scriptendwait%
  goto okay
)

:done
echo Killing %wget%! [%i%]
echo Killing %wget%! [%i%] >> %log%
echo %time%
echo %time% >> %log%
%taskkill% /f /im "%wget1%"
%sleep% %scriptendwait%
if exist %ntemp% Del /Q %ntemp%
set /a i=0
goto again

:okay
echo Done downloading!
echo Done downloading! >> %log%
echo %time%
echo %time% >> %log%
if not exist %ntemp% (
   echo Something went wrong creating headline news file, setting up a dummy!
   echo Something went wrong creating headline news file, setting up a dummy! >> %log%
   if exist %nwav% Del /Q %nwav%
   %tts% -n %voice% -t %noops% -w %nwav% -e 500 -a 750 -v 85 -se %silencetime% -sb %silencetime%
   if exist %nwav% (
      if exist %ntemp% Del /Q %ntemp%
      %ffmpeg% -loglevel %ffmpeglvl% -i %nwav% -ac 1 -ab %ab% -ar %ar% -y  %ntemp%
      if %ERRORLEVEL% GTR 0 echo Unable to create a news media file!
  )
)
if exist %ntemp% (
   echo Processing the headline news file!
   echo Processing the headline news file! >> %log%
   if exist %ntemp1% Del /Q %ntemp1%
   %ffmpeg% -loglevel %ffmpeglvl% -i %ntemp% -ar %ar% -y %ntemp1%
   if %ERRORLEVEL% GTR 0 (
      echo Unable to create a news media file!
      echo Unable to create a news media file! >> %log%
   )
) else (
   echo No News file was created!
   echo No News file was created! >> %log%
)
echo ntemp=%ntemp%

if "%~2" EQU "gas" goto gas
if "%~2" EQU "weather" goto weather
goto combined

:weather
echo ...
echo ... >> %log%
echo Creating the weather file
echo Creating the weather file >> %log%
echo %time%
echo %time% >> %log%
if exist %wtemp% Del /Q %wtemp%
echo Running %php% script %weatherscript%
echo On file %wtemp%, %tdir% and %ldir%
echo Running %php% script %weatherscript% >> %log% 
echo On file %wtemp%, %tdir% and %ldir% >> %log%
%php% %weatherscript% %wtemp% %tdir% %ldir%
if exist %wtemp% (
   echo Converting the weather file from text to speech!
   echo Converting the weather file from text to speech! >> %log%
   if exist %wwtemp% Del /Q %wwtemp%
   %tts% -n %voice% -f %wtemp% -w %wwtemp% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
) else (
   echo Creating a dummy weather file!
   echo Creating a dummy weather file! >> %log%
   if exist %wwtemp% Del /Q %wwtemp%
   %tts% -n %voice% -t %woops% -w %wwtemp% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
)
if exist %wwtemp% (
   echo Processing the weather file!
   echo Processing the weather file! >> %log%
   if exist %wmtemp% Del /Q %wmtemp%
   %ffmpeg% -loglevel %ffmpeglvl% -i %wwtemp% -ac 1 -ab %ab% -ar %ar% -y %wmtemp%
)

if "%~2" EQU "gas" goto gas
if "%~3" EQU "gas" goto gas
goto combined

:gas
echo ...
echo ... >> %log%
echo Creating the gas price file
echo Creating the gas price file >> %log%
echo %time%
echo %time% >> %log%
if exist %gastxt% Del /Q %gastxt%
echo Running %php% script %gsscript%
echo On file %gastxt%,  %tdir% and %ldir%
echo Running %php% script %gsscript% >> %log%
echo On file %gastxt%,  %tdir% and %ldir% >> %log%
%php% %gasscript% %gastxt% %tdir% %ldir%
if exist %gastxt% (
   if exist %gassrt% Del /Q %gassrt% >> %log%
   echo Sorting the gas price text file!
   echo Sorting the gas price text file! >> %log%
   %csort% %sort_switches% %gastxt% %gassrt%
   if %ERRORLEVEL% GTR 0 (
      echo Unable to sort the gas price file!
      echo Unable to sort the gas price file! >> %log%
      if exist %gassrt% Del /Q %gassrt%
   )
   if exist %gassrt% (
      copy /b %gassrt% %wwwtxt% >> %log%
      if not exist %wwwtxt% (
         echo The file copy command failed, file %wwwtxt% does not exist!
         echo The file copy command failed, file %wwwtxt% does not exist! >> %log%
      ) else (
         echo Processing the www gas price file
         echo Processing the www gas price file >> %log%
         %fnr% %fnr_switches% --dir %wamp% --fileMask %wwstxt% --useRegEx --find ";;" --replace ""
         if %ERRORLEVEL% GTR 0 (
            echo %fnr% failed to update the %wwwtxt% file!
            echo %fnr% failed to update the %wwwtxt% file! >> %log%
         )
      )
      echo Converting sorted gas price file from text to speech!
      echo Converting sorted gas price file from text to speech! >> %log%
      if exist %gaswav% Del /Q %gaswav%
      %tts% -n %voice% -f %gassrt% -w %gaswav% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
      if not exist %gaswav% (
         echo Creating a dummy gas price file!
         echo Creating a dummy gas price file! >> %log%
         if exist %gaswav% Del /Q %gaswav%
         %tts% -n %voice% -t %goops% -w %gaswav% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
      )
   ) else (
      if exist %gastxt% (
         copy /b %gastxt% %wwwtxt% >> %log%
         if not exist %wwwtxt% (
            echo The copy command failed, file %wwwtxt% does not exist!
            echo The copy command failed, file %wwwtxt% does not exist! >> %log%
         ) else (
            echo Processing the www gas price file
            echo Processing the www gas price file >> %log%
            %fnr% %fnr_switches% --dir %wamp% --fileMask %wwstxt% --useRegEx --find ";;" --replace ""
            if %ERRORLEVEL% GTR 0 (
               echo %fnr% failed to update the %wwwtxt% file!
               echo %fnr% failed to update the %wwwtxt% file! >> %log%
            )
         )
         echo Converting gas price file from text to speech!
         echo Converting gas price file from text to speech! >> %log%
         if exist %gaswav% Del /Q %gaswav%
         %tts% -n %voice% -f %gastxt% -w %gaswav% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
         if not exist %gaswav% (
            echo Creating a dummy gas price file!
            echo Creating a dummy gas price file! >> %log%
            if exist %gaswav% Del /Q %gaswav%
            %tts% -n %voice% -t %goops% -w %gaswav% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
         )
      ) else (
         echo Unable to create gas price file!
         echo Unable to create gas price file! >> %log%
         if exist %gaswav% Del /Q %gaswav%
         %tts% -n %voice% -t %goops% -w %gaswav% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
      )
   )
) else (
   echo Creating a dummy gas price file!
   echo Creating a dummy gas price file! >> %log%
   if exist %gaswav% Del /Q %gaswav%
   %tts% -n %voice% -t %goops% -w %gaswav% -e 500 -a 750 -v 85 -fr 44 -se %silencetime% -sb %silencetime%
)

if exist %gaswav% (
   echo Processing the gas price file
   echo Processing the gas price file >> %log%
   if exist %gasmp3% Del /Q %gasmp3%
   %ffmpeg% -loglevel %ffmpeglvl% -i %gaswav% -ac 1 -ab %ab% -ar %ar% -y %gasmp3%
)

rem goto combined

:combined
echo ...
echo ... >> %log%
echo Combining...
echo Combining... >> %log%
echo %time%
echo %time% >> %log%
if exist %ntemp1% (
   echo Creating a headline news file!
   echo Creating a headline news file! >> %log%
   if exist %nmp3% Del /Q %nmp3%
   copy /b %ntemp1% %nmp3% >> %log%
   echo wmtemp=%wmtemp%
   if exist %wmtemp% (
      echo Creating a local weather file!
      echo Creating a local weather file! >> %log%
      if exist %wmp3a% Del /Q %wmp3a%
      copy /b %wmtemp% %wmp3a% >> %log%
      echo wmp3a=%wmp3a%
      echo Creating a weather file!
      echo Creating a weather file! >> %log%
      if exist %wmp3% Del /Q %wmp3%
      copy /b %jingle2%+%wmtemp%+%jingleL% %wmp3% >> %log%
      echo Creating a headline-news with weather file!
      echo Creating a headline-news with weather file! >> %log%
      if exist %nwmp3% Del /Q %nwmp3%
      copy /b %jingle1%+%ntemp1%+%jingle2%+%wmtemp%+%jingleL% %nwmp3% >> %log%
      if exist %gasmp3% (
         echo Creating a local gas price file
         echo Creating a local gas price file >> %log%
         if exist %gmp3% Del /Q %gmp3%
         copy /b %gasmp3% %gmp3% >> %log%
         echo Creating a weather plus gas price file!
         echo Creating a weather plus gas price file! >> %log%
         if exist %wgmp3% Del /Q %wgmp3%
         copy /b %jingle2%+%wmtemp%+%jingle3%+%gasmp3%+%jingleL% %wgmp3% >> %log%
         echo Creating a headline-news plus weather and gas price file!
         echo Creating a headline-news plus weather and gas price file! >> %log%
         if exist %nwgmp3% Del /Q %nwgmp3%
         copy /b %jingle1%+%ntemp1%+%jingle2%+%wmtemp%+%jingle3%+%gasmp3%+%jingleL% %nwgmp3% >> %log%
      ) else (
         echo Creating a dummy gas price file!
         echo Creating a dummy gas price file! >> %log%
         if exist %gmp3% Del /Q %gmp3%
         copy /b %jingle3% %gmp3% >> %log%
         echo Creating a dummy weather plus gas price file!
         echo Creating a dummy weather plus gas price file! >> %log%
         if exist %wgmp3% Del /Q %wgmp3%
         copy /b %jingle2%+%wmtemp%+%jingleL% %wgmp3% >> %log%
         echo Creating a headline news plus weather and no gas price file!
         echo Creating a headline news plus weather and no gas price file! >> %log%
         if exist %nwgmp3% Del /Q %nwgmp3%
         copy /b %jingle1%+%ntemp1%+%jingle2%+%wmtemp%+%jingleL% %nwgmp3% >> %log%
      )
      echo Deleting %gasmp3% and %wmtemp%!
      echo Deleting %gasmp3% and %wmtemp%! >> %log%
      if exist %gasmp3% Del /Q %gasmp3%
      if exist %wmtemp% Del /Q %wmtemp%
   ) else (
      echo Creating a dummy local weather file!
      echo Creating a dummy local weather file! >> %log%
      if exist %wmp3a% Del /Q %wmp3a%
      copy /b %jingle2% %wmp3a% >> %log%
      echo Creating a dummy weather combined file!
      echo Creating a dummy weather combined file! >> %log%
      if exist %wmp3% Del /Q %wmp3%
      copy /b %jingle2% %wmp3% >> %log%
      echo Creating a headline news with no weather combined file!
      echo Creating a headline news with no weather combined file! >> %log%
      if exist %nwmp3% Del /Q %nwmp3%
      copy /b %jingle1%+%ntemp1%+%jingleL% %nwmp3% >> %log%
      if exist %gasmp3% (
         echo Creating a local gas price file
         echo Creating a local gas price file >> %log%
         if exist %gmp3% Del /Q %gmp3%
         copy /b %gasmp3% %gmp3% >> %log%
         echo Creating a no weather plus gas price file!
         echo Creating a no weather plus gas price file! >> %log%
         if exist %wgmp3% Del /Q %wgmp3%
         copy /b %jingle3%+%gasmp3%+%jingleL% %wgmp3% >> %log%
         echo Creating a headline-news plus no weather and gas price file!
         echo Creating a headline-news plus no weather and gas price file! >> %log%
         if exist %nwgmp3% Del /Q %nwgmp3%
         copy /b %jingle1%+%ntemp1%+%jingle3%+%gasmp3%+%jingleL% %nwgmp3% >> %log%   
      ) else (
         echo Creating a dummy gas price file!
         echo Creating a dummy gas price file! >> %log%
         if exist %gmp3% Del /Q %gmp3%
         copy /b %jingle3% %gmp3% >> %log%
         echo Creating a dummy weather plus gas price file!
         echo Creating a dummy weather plus gas price file! >> %log%
         if exist %wgmp3% Del /Q %wgmp3%
         copy /b %jingleL% %wgmp3% >> %log%
         echo Creating a headline news plus no weather and no gas price file!
         echo Creating a headline news plus no weather and no gas price file! >> %log%
         if exist %nwgmp3% Del /Q %nwgmp3%
         copy /b %jingle1%+%ntemp1%+%jingleL% %nwgmp3% >> %log%
      )
      echo Deleting %gasmp3%!
      echo Deleting %gasmp3%! >> %log%
      if exist %gasmp3% Del /Q %gasmp3%      
   )
   echo Deleting %ntemp1%!
   echo Deleting %ntemp1%! >> %log%
   if exist %ntemp1% Del /Q %ntemp1%  
) else (
   echo Creating a dummy headline news file!
   echo Creating a dummy headline news file! >> %log%
   if exist %nmp3% Del /Q %nmp3%
   copy /b %jingle3% %nmp3% >> %log%
   echo wmtemp=%wmtemp%
   if exist %wmtemp% (
      echo Creating a local weather file!
      echo Creating a local weather file! >> %log%
      if exist %wmp3a% Del /Q %wmp3a%
      copy /b %wmtemp% %wmp3a% >> %log%
      echo wmp3a=%wmp3a%
      echo Creating a weather combined file!
      echo Creating a weather combined file! >> %log%
      if exist %wmp3% Del /Q %wmp3%
      copy /b %jingle2%+%wmtemp%+%jingle3% %wmp3% >> %log%
      echo Creating a no headline news with weather combined file!
      echo Creating a no headline news with weather combined file! >> %log%
      if exist %nwmp3% Del /Q %nwmp3%
      copy /b %jingle2%+%wmtemp%+%jingle3% %nwmp3% >> %log%
   ) else (
      echo Creating a dummy local weather file!
      echo Creating a dummy local weather file! >> %log%
      if exist %wmp3a% Del /Q %wmp3a%
      copy /b %jingle2% %wmp3a% >> %log%
      echo Creating a dummy weather combined file!
      echo Creating a dummy weather combined file! >> %log%
      if exist %wmp3% Del /Q %wmp3%
      copy /b %jingle2%+%jingle3% %wmp3% >> %log%
      echo Creating dummy headline news with weather combined file!
      echo Creating dummy headline news with weather combined file! >> %log%
      copy /b %jingle3% %nwmp3% >> %log%
      if exist %gasmp3% (
         echo Creating a local gas price file
         echo Creating a local gas price file >> %log%
         if exist %gmp3% Del /Q %gmp3%
         copy /b %gasmp3% %gmp3% >> %log%
         echo Creating a no weather plus gas price file!
         echo Creating a no weather plus gas price file! >> %log%
         if exist %wgmp3% Del /Q %wgmp3%
         copy /b %jingle3%+%gasmp3%+%jingleL% %wgmp3% >> %log%
         echo Creating a no headline-news plus no weather and gas price file!
         echo Creating a no headline-news plus no weather and gas price file! >> %log%
         if exist %nwgmp3% Del /Q %nwgmp3%
         copy /b %jingle3%+%gasmp3%+%jingleL% %nwgmp3% >> %log%
      ) else (
         echo Creating a dummy gas price file!
         echo Creating a dummy gas price file! >> %log%
         if exist %gmp3% Del /Q %gmp3a%
         copy /b %jingle3% %gmp3% >> %log%
         echo Creating a dummy weather plus gas price file!
         echo Creating a dummy weather plus gas price file! >> %log%
         if exist %wgmp3% Del /Q %wgmp3%
         copy /b %jingleL% %wgmp3% >> %log%
         echo Creating a dummy headline news plus weather and gas price file!
         echo Creating a dummy headline news plus weather and gas price file! >> %log%
         if exist %nwgmp3% Del /Q %nwgmp3%
         copy /b %jingleL% %nwgmp3% >> %log%
      )
      echo Deleting %gasmp3%!
      echo Deleting %gasmp3%! >> %log%
      if exist %gasmp3% Del /Q %gasmp3%
   )
   echo Deleting %wmtemp%!
   echo Deleting %wmtemp%! >> %log%
   if exist %wmtemp% Del /Q %wmtemp%
)

:id3
echo ...
echo ... >> %log%
echo Setting ID3 tags on all production files!
echo Setting ID3 tags on all production files! >> %log%
echo %time%
echo %time% >> %log%
if exist %nmp3%   %id3% --title %ntitle%  --artist %nartist%  --genre %genre% %nmp3%
if exist %nwmp3%  %id3% --title %ctitle%  --artist %cartist%  --genre %genre% %nwmp3%
if exist %wmp3%   %id3% --title %wtitlea% --artist %wartista% --genre %genre% %wmp3%
if exist %wmp3a%  %id3% --title %wtitle%  --artist %wartist%  --genre %genre% %wmp3a%
if exist %gmp3%   %id3% --title %gtitle%  --artist %gartist%  --genre %genre% %gmp3%
if exist %wgmp3%  %id3% --title %wgtitle% --artist %wgartist% --genre %genre% %wgmp3%
if exist %nwgmp3% %id3% --title %ctitlea% --artist %cartista% --genre %genre% %nwgmp3%

:mp3gain
echo ...
echo ... >> %log%
echo Setting replay gain on all production files!
echo Setting replay gain on all production files! >> %log%
echo %time%
echo %time% >> %log%
goto nomp3gain

if exist %nmp3%   %mp3gain% %mp3gain_switches% %nmp3%
if exist %nwmp3%  %mp3gain% %mp3gain_switches% %nwmp3%
if exist %wmp3%   %mp3gain% %mp3gain_switches% %wmp3%
if exist %wmp3a%  %mp3gain% %mp3gain_switches% %wmp3a%
if exist %gmp3%   %mp3gain% %mp3gain_switches% %gmp3%
if exist %wgmp3%  %mp3gain% %mp3gain_switches% %wgmp3%
if exist %nwgmp3% %mp3gain% %mp3gain_switches% %nwgmp3%

:nomp3gain
echo %time%
echo %time% >> %log%
goto endit

rem ==============================================================================

:wgetit

echo ...
echo ... >> %logw%
echo WGET invoked with arguments: %*
echo WGET invoked with arguments: %* >> %logw%
echo %time%
echo %time% >> %logw%
echo Checking arguments now...
echo Checking arguments now... >> %logw%
if "%~2" NEQ "" (
   set savefilemp3=%~2
   set savefilewav=%~n2
   set savefilewav=%savefilewav%.wav
) else (
   set savefilemp3=%ntemp%
   set savefilewav=%nwav%
)

:again_wgetit
if "%~3" NEQ "" (
   set url=%3
) else (
   set url=
)

if "%url%" EQU "" goto wgetiterror
if exist %savefilemp3% Del /Q %savefilemp3%

echo Downloading headline news from: %url%
echo Downloading headline news from: %url% >> %logw%
%wget% --no-check-certificate --no-cache --progress=%wgettype% -O %savefilemp3% %url%
if %ERRORLEVEL% NEQ 0 (
   echo Download error, attempting different url for downloading headline news!
   echo Download error, attempting different url for downloading headline news! >> %logw%
   if exist %savefilemp3% Del /Q %savefilemp3%
   rem set /a j=j+1
   rem if %j% geq %maxjcnt% goto wgetiterror
   shift /3
   goto again_wgetit
) else (
   echo Done downloading healine news from: %url%
   echo Done downloading healine news from: %url% >> %logw%
)
goto wgetitcheck

:wgetiterror
echo Deleting %savefilemp3% because the download was incomplete!
echo Deleting %savefilemp3% because the download was incomplete! >> %logw%
if exist %savefilemp3% Del /Q %savefilemp3%

:wgetitcheck
if not exist %savefilemp3% (
   echo Creating a dummy headline news file!
   echo Creating a dummy headline news file! >> %logw%
   if exist %savefilewav% Del /Q %savefilewav%
   %tts% -n %voice% -t %noops% -w %savefilewav% -e 500 -a 750 -v 85 -se %silencetime% -sb %silencetime%
   if exist %savefilemp3% Del /Q %savefilemp3%
   if exist %savefilewav% (
      echo Processing dummy headline news file!
      echo Processing dummy headline news file! >> %logw%
      %ffmpeg% -loglevel %ffmpeglvl% -i %savefilewav% -ac 1 -ab %ab% -ar %ar% -y %savefilemp3%
   )
)
if not exist %savefilemp3% (
   echo No headline news file was created!
   echo No headline news file was created! >> %logw%
) else (
   echo Done!
   echo Done! >> %logw%
)
echo %time%
echo %time% >> %logw%
%sleep% %scriptendwait%
endlocal
popd
exit

rem ==============================================================================

:php
if exist %logp%         Del /Q %logp%
echo ...
echo ... >> %logp%
echo PHP arguments found: %*
echo PHP arguments found: %* >> %logp%
echo %time%
echo %time% >> %logp%
if not exist %mystamp% goto phpgo

set /p oldstamp=<%mystamp%
echo oldstamp=%oldstamp%
echo oldstamp=%oldstamp% >> %logp%
rem set tm=%tme:~0,2%:%tme:~3,2%:%tme:~6,2%
set tm=%time:~0,2%:%time:~3,2%:%time:~6,2%
set tm=%tm: =0%
echo tm=%tm%
echo tm=%tm% >> %logp%
set dt=%date:~-4%/%date:~4,2%/%date:~7,2%
set dt=%dt: =0%
echo dt=%dt%
echo dt=%dt% >> %logp%
set curstamp=%dt% - %tm%
echo curstamp=%curstamp%
echo curstamp=%curstamp% >> %logp%
echo "oldstamp(0,12)=%oldstamp:~0,12%"=="curstamp(0,12)=%curstamp:~0,12%"?
echo "oldstamp(0,12)=%oldstamp:~0,12%"=="curstamp(0,12)=%curstamp:~0,12%"? >>%logp%
if "%oldstamp:~0,12%" NEQ "%curstamp:~0,12%" goto phpendit

echo oldstamp(13,2)=%oldstamp:~13,2%
echo oldstamp(13,2)=%oldstamp:~13,2% >> %logp%
set tmp=%oldstamp:~13,2%
if "%oldstamp:~13,1%" EQU "0" set tmp=%oldstamp:~14,1%
echo tmp0=%tmp%
echo tmp0=%tmp% >> %logp%
set /A tmp1=%tmp% + 1 > nul
echo tmp1=%tmp1%
echo tmp1=%tmp1% >> %logp%
if %tmp1% LSS 10 (
   set tmp1=0%tmp1%
)
echo tmp1=%tmp1%
echo tmp1=%tmp1% >> %logp%
if %tmp1% GEQ 24 (
   set tmp1=00
)
echo tmp1=%tmp1%
echo tmp1=%tmp1% >> %logp%
echo tmp1=%tmp1%==curstamp(13,2)=%curstamp:~13,2%?
echo tmp1=%tmp1%==curstamp(13,2)=%curstamp:~13,2%? >> %logp%
if "%tmp1%" EQU "%curstamp:~13,2%" goto phpgo

:phpendit
echo "!!! tmp1=%tmp1% <> curstamp(13,2)=%curstamp:~13,2% !!!"
echo "!!! tmp1=%tmp1% <> curstamp(13,2)=%curstamp:~13,2% !!!" >> %logp%
goto endit1

:phpgo
echo Date - time test passed!
echo Date - time test passed! >> %logp%
set sargs=""
if "%~2" EQU "news" set sargs=%nartist%
if "%~2" EQU "weather" set sargs="" %wartist%
if "%~2" EQU "gas" set sargs="" "" %gartist%
if "%~3" EQU "weather" set sargs=%sargs% %wartist%
if "%~3" EQU "gas" set sargs=%sargs% %gartist%
if "%~4" EQU "gas" set sargs=%sargs% %gartist%
echo Executing: %php% %rdjscript% %sargs%
echo Executing: %php% %rdjscript% %sargs% >> %logp%
%php% %rdjscript% %sargs%
echo %time%
echo %time% >> %logp%
goto endit1

rem ==============================================================================

:endit
echo ...
echo ... >> %log%
echo Endit...
echo Endit... >> %log%
echo %time%
echo %time% >> %log%
if exist %mystamp% Del /Q %mystamp%
rem set tm=%tme:~0,2%:%tme:~3,2%:%tme:~6,2%
set tm=%time:~0,2%:%time:~3,2%:%time:~6,2%
set tm=%tm: =0%
echo tm=%tm%
echo tm=%tm% >> %log%
set dt=%date:~-4%/%date:~4,2%/%date:~7,2%
set dt=%dt: =0%
echo dt=%dt%
echo dt=%dt% >> %log%
echo %dt% - %tm% > %mystamp%
echo Date in %mystamp%: %dt% - %tm%
echo Date in %mystamp%: %dt% - %tm% >> %log%
:endit1
echo ...
echo Done!
%sleep% %scriptendwait%
endlocal
popd
