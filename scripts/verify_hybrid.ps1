# scripts/verify_hybrid.ps1
# Repeatable non-destructive smoke verification for the NEXA Hybrid Multi-Provider Platform.
# Strictly FREE_ONLY: sends zero paid API requests and cleans up its temporary test user.

$ErrorActionPreference = 'Stop'
$base = if ($env:NEXA_API_URL) { $env:NEXA_API_URL } else { 'http://localhost:8888/api/v1' }
$email = "smoke_$([int](Get-Date -UFormat %s))@example.com"
$pass = 'SmokePass123!@#'

Write-Host "Checking $base ..."
$health = Invoke-RestMethod -Uri ($base -replace '/api/v1$','/healthz') -Method GET
if ($health.status -ne 'ok') { throw "API /healthz failed" }
Write-Host "[PASS] API /healthz OK"

try {
  Invoke-RestMethod -Uri "$base/orchestrator/models" -Method GET | Out-Null
  throw "Expected 401 unauthenticated"
} catch {
  if ($_.Exception.Response.StatusCode.value__ -ne 401) { throw }
  Write-Host "[PASS] Unauthenticated /orchestrator/models -> 401"
}

$reg = Invoke-RestMethod -Uri "$base/auth/register" -Method POST -ContentType 'application/json' -Body (@{
  email = $email; password = $pass; full_name = 'Smoke Verifier'
} | ConvertTo-Json)
$token = if ($reg.access_token) { $reg.access_token } else { $reg.token }
if (-not $token) {
  $lg = Invoke-RestMethod -Uri "$base/auth/login" -Method POST -ContentType 'application/json' -Body (@{
    email = $email; password = $pass
  } | ConvertTo-Json)
  $token = if ($lg.access_token) { $lg.access_token } else { $lg.token }
}
$hdr = @{ Authorization = "Bearer $token" }
$uid = (Invoke-RestMethod -Uri "$base/user/profile" -Method GET -Headers $hdr).id

try {
  $models = Invoke-RestMethod -Uri "$base/orchestrator/models" -Method GET -Headers $hdr
  if ($models.billing_mode -ne 'FREE_ONLY' -or -not $models.free_only) {
    throw "Expected AI_BILLING_MODE=FREE_ONLY, got $($models.billing_mode)"
  }
  $sora = $models.models | Where-Object { $_.metadata.id -eq 'openai/sora-2' }
  if (-not $sora.metadata.retired) { throw "Sora must remain retired" }
  Write-Host "[PASS] /orchestrator/models FREE_ONLY, $($models.models.Count) adapters, Sora retired"

  $st = Invoke-RestMethod -Uri "$base/orchestrator/status" -Method GET -Headers $hdr
  if ($null -eq $st.queues.video_jobs_stream_len) { throw "Missing stream status" }
  Write-Host "[PASS] /orchestrator/status OK (stream_len=$($st.queues.video_jobs_stream_len), pending=$($st.queues.video_jobs_stream_pending))"
} finally {
  docker exec ai-video-db psql -U aivideo -d aivideo -c "DELETE FROM users WHERE id = '$uid';" | Out-Null
  Write-Host "[CLEANUP] Removed smoke user $email"
}
