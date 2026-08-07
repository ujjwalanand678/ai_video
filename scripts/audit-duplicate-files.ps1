# audit-duplicate-files.ps1
# Issue #4: scan project for case-insensitive duplicate filenames in the same directory
# (excluding vendored third-party repos and .git)
$projRoot = (Get-Location).Path
$excludeDirs = @('sorafm-main', 'Hunyuan', 'Wan', 'LongCat', 'SkyReels', 'Stable-Video-Diffusion', '.git')

$files = Get-ChildItem -Path $projRoot -Recurse -File -Force | Where-Object {
    $rel = $_.FullName.Substring($projRoot.Length + 1)
    $parts = $rel -split '\\'
    $isExcluded = $parts | Where-Object { $_ -in $excludeDirs }
    -not $isExcluded
}

Write-Output "TOTAL_FILES=$($files.Count)"

$collisions = $files | Group-Object { ($_.DirectoryName + '|' + $_.Name.ToLowerInvariant()) } | Where-Object { $_.Count -gt 1 }
Write-Output "COLLISION_GROUPS=$($collisions.Count)"
if ($collisions) {
    $collisions | ForEach-Object {
        $_.Group | ForEach-Object { Write-Output ("DUP: " + $_.FullName) }
    }
}

Write-Output "=== FILE LIST BY DIRECTORY ==="
$files | Group-Object DirectoryName | Sort-Object Name | ForEach-Object {
    Write-Output ("--- " + $_.Name)
    $_.Group | Sort-Object Name | ForEach-Object { Write-Output ("    " + $_.Name) }
}