# 검사 후 worklog-autofill.exe 를 만든다. 실제 엑셀 시험까지 하려면: .\build.ps1 -Excel
param([switch]$Excel)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
function Invoke-Go { & go @args; if ($LASTEXITCODE -ne 0) { throw "go $($args -join ' ') 실패" } }
Invoke-Go vet ./...
Invoke-Go test -count=1 ./...
if ($Excel) { Invoke-Go test -count=1 -tags excel ./... }
$env:CGO_ENABLED = '0'; $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
Invoke-Go build -trimpath '-ldflags=-s -w -H windowsgui' -o worklog-autofill.exe .
Get-Item worklog-autofill.exe | Select-Object Name, Length
Get-FileHash worklog-autofill.exe -Algorithm SHA256 | Select-Object -ExpandProperty Hash
