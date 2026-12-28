@echo off
rem nxy: lanzador de la shell instalada (CMD y PowerShell). Lo escribe el instalador y no cambia al actualizar.
rem Lee ..\state y corre la version en uso. Sin etiquetas ni goto: cmd los lee mal en un archivo con LF.
setlocal DisableDelayedExpansion
set "NXY_SHELL_FAILED="
set "NXYL_OWN="
set "NXYL_CUR="
set "NXYL_PREV="
set "NXYL_RUN="
set "NXYL_BACK="
if "%~1"=="" set "NXYL_OWN=1"
if "%~1"=="shell" set "NXYL_OWN=1"
if "%~1"=="update" set "NXYL_OWN=1"
if "%~1"=="config" set "NXYL_OWN=1"
if "%~1"=="doctor" set "NXYL_OWN=1"
if "%~1"=="version" set "NXYL_OWN=1"
rem Los demas comandos son del plugin, si esta: sin call, su codigo de salida es el que queda.
if not defined NXYL_OWN if exist "%~dp0..\..\bin\nxy.cmd" "%~dp0..\..\bin\nxy.cmd" %*
if exist "%~dp0..\state" for /f "usebackq tokens=1,* delims==" %%a in ("%~dp0..\state") do if "%%a"=="current" set "NXYL_CUR=%%b"
if exist "%~dp0..\state" for /f "usebackq tokens=1,* delims==" %%a in ("%~dp0..\state") do if "%%a"=="previous" set "NXYL_PREV=%%b"
if "%~1"=="update" if "%~2"=="--back" set "NXYL_BACK=1"
if "%~1"=="update" if "%~3"=="--back" set "NXYL_BACK=1"
if "%~1"=="update" if "%~4"=="--back" set "NXYL_BACK=1"
rem Una version arranca si contesta version. Con update --back va primero la anterior.
if defined NXYL_BACK if defined NXYL_PREV "%~dp0..\%NXYL_PREV%\nxy.exe" version <nul >nul 2>nul && set "NXYL_RUN=%NXYL_PREV%"
if not defined NXYL_RUN if defined NXYL_CUR "%~dp0..\%NXYL_CUR%\nxy.exe" version <nul >nul 2>nul && set "NXYL_RUN=%NXYL_CUR%"
if not defined NXYL_RUN if defined NXYL_PREV "%~dp0..\%NXYL_PREV%\nxy.exe" version <nul >nul 2>nul && set "NXYL_RUN=%NXYL_PREV%"
if not defined NXYL_BACK if defined NXYL_CUR if defined NXYL_RUN if not "%NXYL_RUN%"=="%NXYL_CUR%" set "NXY_SHELL_FAILED=%NXYL_CUR%"
if not defined NXYL_RUN >&2 echo {none}
if not defined NXYL_RUN >&2 echo powershell -c "irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1 | iex"
if not defined NXYL_RUN exit /b 1
"%~dp0..\%NXYL_RUN%\nxy.exe" %*
exit /b %ERRORLEVEL%
