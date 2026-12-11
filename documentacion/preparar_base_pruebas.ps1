param(
    [string]$Salida = (Join-Path $PSScriptRoot '..\tmp\base_pruebas_aridos.sql')
)

$ErrorActionPreference = 'Stop'
$migraciones = @(
    'base_de_datos.sql'
    'migracion_flujo_aridos_rapa_nui.sql'
    'migracion_registro_publico.sql'
    'migracion_retiro_qr_aridos.sql'
    'migracion_compra_directa_aridos.sql'
    'migracion_venta_presencial_aridos.sql'
    'migracion_correos_copia_aridos.sql'
    'migracion_fecha_retiro_aridos.sql'
    'migracion_tramites_municipales_aridos.sql'
    'migracion_avisos_tramite_aridos.sql'
    'migracion_encuesta_tramite_aridos.sql'
    'migracion_dashboard_aridos.sql'
    'migracion_memo_cim_aridos.sql'
    'migracion_retiro_camion_aridos.sql'
    'migracion_perfil_estadisticas_aridos.sql'
)

$bloques = foreach ($migracion in $migraciones) {
    $sql = [IO.File]::ReadAllText((Join-Path $PSScriptRoot $migracion))
    $sql = $sql -replace '\bgestion_aridos\b', 'gestion_aridos_pruebas'
    "-- $migracion`r`n" + $sql.TrimEnd()
}

$ruta = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Salida)
[IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($ruta)) | Out-Null
$contenido = "-- Instalación de ensayo de Áridos. Ejecutar como script completo en DBeaver.`r`n" +
    ($bloques -join "`r`n`r`n") + "`r`n"
[IO.File]::WriteAllText($ruta, $contenido, [Text.UTF8Encoding]::new($false))
Write-Output $ruta
