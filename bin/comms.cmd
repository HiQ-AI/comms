@echo off
python.exe -X utf8 "%~dp0comms.py" %*
exit /b %errorlevel%
