<#
.SYNOPSIS
  Chay kiem tra tranh chap du lieu (go test -race) cho src/swarm va src/group.

.DESCRIPTION
  -race can gcc, ma may Windows thuong khong co, nen chay trong Docker (image
  golang). Phai mo Docker Desktop truoc. Lan dau mat them vai phut de tai image.
  Cac canh bao co san cua croc goc va thu vien nam trong race-bo-qua.txt, kem
  ly do; canh bao nao khac deu lam test hong.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File .\scripts\group\race.ps1
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File .\scripts\group\race.ps1 -Count 3
#>
param([int]$Count = 1)

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$goVersion = ((Get-Content (Join-Path $repoRoot "go.mod")) -match '^go ')[0].Split(" ")[1]
# Tren Windows, git doi race-bo-qua.txt sang CRLF, ma -race khong doc duoc, nen bo CR truoc.
$run = "tr -d '\r' < scripts/group/race-bo-qua.txt > /tmp/bo-qua.txt && GORACE=suppressions=/tmp/bo-qua.txt go test -race -count=$Count -timeout 20m ./src/swarm ./src/group"
docker run --rm -v "${repoRoot}:/src:ro" -v croc-ltm-gomod:/go/pkg/mod -v croc-ltm-gocache:/root/.cache/go-build `
    -w /src -e GOFLAGS=-buildvcs=false "golang:$goVersion" sh -c $run
if ($LASTEXITCODE -eq 0) { Write-Host "OK: khong co tranh chap du lieu." } else { Write-Host "HONG: xem dong 'WARNING: DATA RACE' hoac '--- FAIL' o tren." }
exit $LASTEXITCODE
