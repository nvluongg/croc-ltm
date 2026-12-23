<#
  Đo `croc group` trên MỘT máy Windows bằng scripts\group\thu-1-may.ps1, ghi thêm vào file CSV.
  Dùng:  .\docsQ\minh-chung\do-windows.ps1 -Csv kq.csv -WorkDir D:\thu-do -Che "swarm,p2p" -N "4,10" -Lan 3 -Throttle 4M
  WorkDir bị xoá và tạo lại ở mỗi lần đo.
#>
param(
    [Parameter(Mandatory)][string]$Csv, [Parameter(Mandatory)][string]$WorkDir,
    [string]$Che = "swarm,p2p", [string]$N = "4", [int]$Lan = 3,
    [int]$SizeMB = 20, [string]$Throttle = "", [int]$RelayPort = 9249
)
$ErrorActionPreference = "Stop"
$thu = Join-Path $PSScriptRoot "..\..\scripts\group\thu-1-may.ps1"
if (-not (Test-Path $Csv)) { "cach,N,lan,file_MB,gioi_han,tong_s,nhan_dung,origin_upload_lan" | Set-Content -Encoding ascii $Csv }
foreach ($l in 1..$Lan) { foreach ($so in $N -split ",") { foreach ($c in $Che -split ",") {
    $ra = & $thu -Members $so -SizeMB $SizeMB -Throttle $Throttle -Mode $c -RelayPort $RelayPort -WorkDir $WorkDir 6>&1 | Out-String
    $tong = [regex]::Match($ra, 'Hoàn tất sau ([\d.]+) s').Groups[1].Value
    $gui = [regex]::Match($ra, 'Origin upload [\d.]+ MiB \(([\d.]+) lần').Groups[1].Value
    if (-not $gui) { $gui = [regex]::Match($ra, 'Origin gửi xong (\d+) lượt').Groups[1].Value }
    $dung = [regex]::Matches($ra, '  KHOP').Count
    "$c,$so,$l,$SizeMB,$(if ($Throttle) { $Throttle } else { 'khong' }),$tong,$dung,$gui" | Add-Content -Encoding ascii $Csv
} } }
