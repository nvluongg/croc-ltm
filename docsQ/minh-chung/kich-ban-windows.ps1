<#
  Chạy thử `croc group --mode swarm` trên MỘT máy Windows bằng chương trình thật:
    1  gửi thư mục có tên tiếng Việt và thư mục con rỗng
    2  người gửi thoát sớm (--leave-when-safe), rồi tắt đột ngột một máy đang giữ dữ liệu
    3  tắt máy nhận giữa chừng, người khác gửi lại cùng nội dung, tải tiếp
  Dùng:  .\docsQ\minh-chung\kich-ban-windows.ps1 -WorkDir D:\thu-swarm        (khoảng 1 phút)
  WorkDir phải là thư mục chưa có.
#>
param(
    [string]$Exe = ".\croc-nvl.exe",
    [Parameter(Mandatory)][string]$WorkDir,
    [int[]]$Muc = @(1, 2, 3),
    [int]$RelayPort = 9219
)
$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$exePath = (Resolve-Path $Exe).Path
if (Test-Path $WorkDir) { throw "$WorkDir đã có, hãy chọn thư mục khác" }
$work = (New-Item -ItemType Directory $WorkDir).FullName
$script:chay = @()

function Chay([string]$ten, [string[]]$thamSo) {
    $q = $thamSo | ForEach-Object { '"' + $_ + '"' }
    $p = Start-Process $exePath -ArgumentList $q -PassThru -WindowStyle Hidden -RedirectStandardOutput "$work\$ten.log" -RedirectStandardError "$work\$ten.err.log"
    $null = $p.Handle   # để đọc được ExitCode sau này
    $script:chay += $p
    $p
}
function Doc([string]$ten) { @(Get-Content "$work\$ten.log" -Encoding UTF8 -ErrorAction SilentlyContinue) }
function Cho([string]$viec, [scriptblock]$dung, [int]$giay = 60) {
    $het = (Get-Date).AddSeconds($giay)
    while (-not (& $dung)) { if ((Get-Date) -gt $het) { throw "Chờ quá lâu: $viec" }; Start-Sleep -Milliseconds 100 }
}
# Gui: chạy người gửi, đặt mã nhóm vào CROC_SECRET (không in ra màn hình).
function Gui([string]$ten, [string[]]$them) {
    $p = Chay $ten (@("group", "send", "--mode", "swarm", "--log-dir", "$work\logs") + $them)
    Cho "mã nhóm của $ten" { (Doc $ten) -match 'CROC_SECRET = "(.+)"' }
    $env:CROC_SECRET = [regex]::Match(((Doc $ten) -join "`n"), 'CROC_SECRET = "(.+)"').Groups[1].Value
    Start-Sleep -Milliseconds 300
    $p
}
function Nhan([string]$ten) { Chay $ten @("group", "join", "--out", "$work\nhan-$ten", "--name", $ten) }
function Sha([string]$f) { if (Test-Path -LiteralPath $f) { (Get-FileHash -LiteralPath $f).Hash } }
# Cay: mọi file (đường dẫn + SHA-256) và mọi thư mục trong $goc.
function Cay([string]$goc) {
    Get-ChildItem -LiteralPath $goc -Recurse -Force | ForEach-Object {
        $r = $_.FullName.Substring($goc.Length)
        if ($_.PSIsContainer) { "$r\ (thư mục)" } else { "$r $(Sha $_.FullName)" }
    } | Sort-Object
}
function FileNgauNhien([string]$duong, [int]$mb) {
    $b = New-Object byte[] ($mb * 1MB); (New-Object Random).NextBytes($b); [IO.File]::WriteAllBytes($duong, $b)
}

try {
    $cong = ($RelayPort..($RelayPort + 4)) -join ","
    Chay "relay" @("relay", "--ports", $cong, "--source-join-limit", "600", "--room-join-limit", "60") | Out-Null
    Start-Sleep -Seconds 1
    $env:CROC_RELAY = "127.0.0.1:$RelayPort"
    $phim = "$work\phim.bin"; FileNgauNhien $phim 20; $shaGoc = Sha $phim

    if ($Muc -contains 1) {
        "== 1. Thư mục tên tiếng Việt, có thư mục con rỗng (3 máy, --throttleUpload 4M)"
        $tm = "$work\nguon\Bài tập lớn"
        New-Item -ItemType Directory "$tm\ảnh\sâu hơn", "$tm\rỗng" | Out-Null
        Copy-Item $phim "$tm\ảnh\phim số 1.bin"
        1..200 | ForEach-Object { [IO.File]::WriteAllText("$tm\ảnh\sâu hơn\ghi chú $_.txt", "ghi chú $_") }
        [IO.File]::WriteAllText("$tm\trống.txt", "")
        $g = Gui "tm-gui" @("--expect", "3", "--throttleUpload", "4M", $tm)
        $m = 1..3 | ForEach-Object { Nhan "tm-$_" }
        Cho "gửi thư mục" { $g.HasExited -and -not ($m | Where-Object { -not $_.HasExited }) }
        $goc = @(Cay $tm)
        1..3 | ForEach-Object {
            $khac = @(Compare-Object $goc @(Cay "$work\nhan-tm-$_\Bài tập lớn"))
            "  tm-${_}: $($goc.Count) mục, $($khac.Count) khác biệt, thư mục rỗng: $(Test-Path "$work\nhan-tm-$_\Bài tập lớn\rỗng")"
        }
        (Doc "tm-gui") -match 'Hoàn tất|Origin upload' | ForEach-Object { "  $_" }
    }

    if ($Muc -contains 2) {
        "== 2. Người gửi thoát sớm, rồi tắt đột ngột một máy đang giữ dữ liệu (4 máy, máy 5 vào muộn, --throttleUpload 2M)"
        $g = Gui "ts-gui" @("--expect", "4", "--throttleUpload", "2M", "--leave-when-safe", $phim)
        $m = @{}; 1..4 | ForEach-Object { $m[$_] = Nhan "ts-$_" }
        Start-Sleep -Seconds 7; $m[5] = Nhan "ts-5"
        Cho "người gửi thoát" { $g.HasExited }
        $dung = @(1..5 | Where-Object { (Sha "$work\nhan-ts-$_\phim.bin") -eq $shaGoc })
        "  người gửi thoát, mã $($g.ExitCode); lúc đó máy có file đúng: $($dung -join ', ')"
        (Doc "ts-gui") -match 'thoát an toàn sau|Origin upload' | ForEach-Object { "  $_" }
        $v = 1..4 | Where-Object { (Doc "ts-$_") -match 'nhờ máy này' } | Select-Object -First 1
        if ($v) { "  tắt đột ngột ts-$v (đang giữ dữ liệu); lúc đó ts-5 đã xong: $($m[5].HasExited)"; Stop-Process -Id $m[$v].Id -Force }
        Cho "các máy còn lại xong" { -not ($m.Values | Where-Object { -not $_.HasExited }) } 90
        $dung = @(1..5 | Where-Object { (Sha "$work\nhan-ts-$_\phim.bin") -eq $shaGoc })
        "  cuối cùng: $($dung.Count)/5 máy có file đúng; ts-5 thoát với mã $($m[5].ExitCode)"
    }

    if ($Muc -contains 3) {
        "== 3. Tắt máy nhận giữa chừng, người khác gửi lại bằng mã mới, tải tiếp (--throttleUpload 4M)"
        $g = Gui "tt-gui1" @("--expect", "1", "--throttleUpload", "4M", $phim)
        $m = Nhan "tt"; Start-Sleep -Seconds 3
        Stop-Process -Id $m.Id -Force; Stop-Process -Id $g.Id -Force; $m.WaitForExit()
        "  đã tắt cả hai; máy nhận có file chưa: $(Test-Path "$work\nhan-tt\phim.bin")"
        New-Item -ItemType Directory "$work\nguoi-khac" | Out-Null; Copy-Item $phim "$work\nguoi-khac\phim.bin"
        $g = Gui "tt-gui2" @("--expect", "1", "$work\nguoi-khac\phim.bin")
        Remove-Item "$work\tt.log"; $m = Nhan "tt"
        Cho "tải tiếp" { $g.HasExited -and $m.HasExited }
        (Doc "tt") -match 'tải dở|nhận đủ' | ForEach-Object { "  $($_ -replace 'Lưu tại .*')" }
        "  SHA-256 khớp bản gốc: $((Sha "$work\nhan-tt\phim.bin") -eq $shaGoc); còn thư mục tạm: $(Test-Path "$work\nhan-tt\.croc-group")"
    }
} finally {
    foreach ($p in $script:chay) { if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue } }
}
