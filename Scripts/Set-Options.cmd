@echo off
pushd c:\RadioDJ

if "%~1" EQU "halloween" goto halloween
if "%~1" EQU "christmas" goto christmas
if "%~1" EQU "normal" goto normal
echo ...
echo Sorry, first argument must be christmas or normal!
echo ...
goto exit

:halloween
if exist settings_general.xml (
   if exist settings_general-halloween.xml (
      copy /V /Y settings_general-halloween.xml settings_general.xml
      if exist DoNot_Restart_RadioDJ_Now.txt (
         rename DoNot_Restart_RadioDJ_Now.txt Restart_RadioDJ_Now.txt > NUL
      )
   )
)
goto exit

:christmas
if exist settings_general.xml (
   if exist settings_general-christmas.xml (
      copy /V /Y settings_general-christmas.xml settings_general.xml
      if exist DoNot_Restart_RadioDJ_Now.txt (
         rename DoNot_Restart_RadioDJ_Now.txt Restart_RadioDJ_Now.txt > NUL
      )
   )
)
goto exit

:normal
if exist settings_general.xml (
   if exist settings_general-normal.xml (
      copy /V /Y settings_general-normal.xml settings_general.xml
      if exist DoNot_Restart_RadioDJ_Now.txt (
         rename DoNot_Restart_RadioDJ_Now.txt Restart_RadioDJ_Now.txt > NUL
      )
   )
)
goto exit

:exit
popd