package i18n

var catalogEs = map[Key]string{
	// CLI general & global flags
	KeyCLIErrorPrefix:       "Error: %v",
	KeyCLIFlagConfig:        "Ruta a config.yaml",
	KeyCLIFlagLang:          "Idioma del CLI (en, es, auto)",
	KeyCLIFlagColor:         "Modo de color ANSI (auto, always, never; también y/n)",
	KeyCLIFlagHelp:          "Muestra ayuda para este comando",
	KeyCLIFlagVersion:       "Muestra la versión instalada",
	KeyCLIUnsupportedLang:   "idioma no soportado %q (soportados: en, es, auto)",
	KeyCLIUnsupportedColor:  "modo de color no soportado %q (soportados: auto, always, never, y, n)",
	KeyCLIUnknownSubcommand: "Subcomando desconocido: %q",
	KeyCLIUsage: `agysync — Respaldo y sincronización multi-SO de conversaciones de Antigravity

Uso:
  agysync [-c|--config <ruta>] [-l|--lang <en|es|auto>] [--color <auto|always|never>] <comando> [opciones]

Comandos:
  init            Crea config.yaml local detectando rutas de Antigravity y proyectos
  config          Consulta o modifica ajustes en config.yaml (list, get, set, unset)
  ignore          Gestiona reglas .agysyncignore de entorno y exclusión (init, path, show, check, edit)
  status          Muestra estado local vs. repositorio (solo lectura)
  push            Exporta conversaciones, genera Markdown y sube cambios a GitHub
  pull            Importa conversaciones de forma aditiva (requiere Antigravity cerrado)
  merge-projects  Lista proyectos locales o fusiona un proyecto duplicado en otro
  export-md       Exporta conversaciones locales a archivos Markdown legibles
  restore-backup  Lista o restaura un respaldo automático pre-sync
  doctor          Verifica dependencias, integridad SQLite, rutas y acceso remoto
  ui              Inicia la interfaz web local embebida en 127.0.0.1
  man             Muestra la página de manual embebida (formateada en TTY o roff crudo)
  version         Muestra la versión instalada

Opciones globales:
  -c, --config <ruta>          Ruta a config.yaml
  -l, --lang <en|es|auto>      Idioma del CLI (en, es, auto)
      --color <modo>           Modo de color ANSI (auto, always, never; también y/n)
  -h, --help                   Muestra ayuda para este comando
  -v, --version                Muestra la versión instalada

Los flags cortos pueden agruparse al estilo POSIX (ej. "agysync push -pP", "agysync pull -fPr").
Usa "agysync <comando> --help" para ver las opciones de cada comando.
`,
	KeyCLIRunInitFirst:  "Ejecuta primero 'agysync init' para crear la configuración local",
	KeyCLIOptionsHeader: "Opciones:",
	KeyCLIWarningPrefix: "[AVISO]",
	KeyCLIUntitled:      "(sin título)",

	// init command
	KeyInitUsageHeader:        "Uso: agysync init [opciones]\n\nCrea config.yaml local detectando rutas de Antigravity y proyectos.",
	KeyInitFlagRemote:         "URL del repositorio privado de GitHub",
	KeyInitFlagMachine:        "Nombre identificador de este equipo",
	KeyInitFlagRepoPath:       "Ruta local donde clonar el repositorio de datos",
	KeyInitFlagBranch:         "Rama Git a usar (por defecto main)",
	KeyInitFlagAgyDir:         "Ruta a ~/.gemini/antigravity",
	KeyInitFlagCfgDir:         "Ruta a ~/.gemini/config",
	KeyInitFlagNonInteractive: "No preguntar por consola",
	KeyInitFlagForce:          "Sobreescribir config.yaml si ya existe",
	KeyInitFileExists:         "El archivo %s ya existe. Usa --force para sobreescribir.",
	KeyInitPromptOverwrite:    "Ya existe %s. ¿Sobreescribir? (s/N)",
	KeyInitCancelled:          "Operación cancelada.",
	KeyInitPromptLanguage:     "Idioma del CLI / Language (en/es/auto) [%s]",
	KeyInitInvalidLanguage:    "Idioma no soportado %q. Usa en, es o auto.",
	KeyInitPromptMachine:      "Nombre de este equipo [%s]",
	KeyInitPromptRemoteURL:    "URL del repo privado en GitHub [%s]",
	KeyInitPromptRepoPath:     "Carpeta local del repo de datos [%s]",
	KeyInitDetectedRoots:      "Raíces detectadas para traducir rutas entre Linux/Windows/macOS:",
	KeyInitPromptAddRoot:      "Agregar o ajustar raíz (formato nombre=/ruta, Enter para continuar)",
	KeyInitInvalidRootFormat:  "Formato inválido. Usa nombre=/ruta (ej. projects=/home/user/projects o projects=C:/Users/user/Projects)",
	KeyInitPromptAnotherRoot:  "Otra raíz (Enter para terminar)",
	KeyInitErrSavingConfig:    "Error guardando configuración: %v",
	KeyInitSavedConfig:        "Configuración guardada en: %s",
	KeyInitConfiguredRoots:    "Raíces configuradas:",
	KeyInitPromptCloneRepo:    "¿Inicializar/clonar ahora el repositorio de datos? (S/n)",
	KeyInitWarnPrepareRepo:    "Aviso al preparar repo: %v",
	KeyInitRepoReady:          "Repositorio listo en: %s",

	// config command
	KeyConfigUsageHeader: `Uso: agysync config <acción> [argumentos]

Consulta o modifica los ajustes de config.yaml.

Acciones:
  list                  Muestra todos los ajustes efectivos en formato clave=valor
  get <clave>           Imprime el valor actual de una clave
  set <clave> <valor>   Actualiza un ajuste (también acepta <clave>=<valor>)
  unset <clave>         Elimina una entrada roots.<nombre> o restablece su valor por defecto

Claves soportadas:
  machine_name, tags (separadas por coma), language (en|es|auto), color (auto|always|never),
  gemini_dir, antigravity_dir, config_dir, repo_path, remote_url, branch, backup_dir,
  roots.<nombre>, sync.include_step_outputs, sync.include_thinking_in_md,
  sync.max_file_size_mb, sync.keep_pre_sync_backups, sync.include_global_rules,
  sync.include_global_skills, sync.include_plugins_manifest, sync.include_mcp_config

Ejecuta "agysync config <acción> --help" para ver detalles de cada acción.`,
	KeyConfigListUsageHeader:    "Uso: agysync config list\n\nLista todas las claves y valores efectivos de configuración.",
	KeyConfigGetUsageHeader:     "Uso: agysync config get <clave>\n\nImprime el valor actual de una clave de configuración.",
	KeyConfigSetUsageHeader:     "Uso: agysync config set <clave> <valor>\n       agysync config set <clave>=<valor>\n\nValida y guarda un valor en config.yaml.",
	KeyConfigUnsetUsageHeader:   "Uso: agysync config unset <clave>\n\nElimina una raíz roots.<nombre> o restablece una clave a su valor por defecto.",
	KeyConfigUnknownAction:      "Acción de config desconocida: %q",
	KeyConfigListArgsErr:        "config list no acepta argumentos posicionales",
	KeyConfigGetArgsErr:         "config get requiere exactamente una clave: agysync config get <clave>",
	KeyConfigSetArgsErr:         "config set requiere <clave> <valor> o <clave>=<valor>",
	KeyConfigUnsetArgsErr:       "config unset requiere exactamente una clave: agysync config unset <clave>",
	KeyConfigUpdated:            "Actualizado %s = %s en %s",
	KeyConfigRootRemoved:        "Eliminado %s de %s",
	KeyConfigResetDefault:       "Restablecido %s al valor por defecto (%s) en %s",
	KeyConfigCleared:            "Limpiado %s en %s",
	KeyConfigErrUnknownKey:      "clave de configuración desconocida %q",
	KeyConfigErrRootNotFound:    "la raíz %q no está definida en config.yaml",
	KeyConfigErrInvalidRootName: "nombre de raíz inválido en %q (usa letras, dígitos, '-' o '_', iniciando con letra o dígito)",
	KeyConfigErrInvalidValue:    "valor inválido para %q: %v",
	KeyConfigWarnRemoteMismatch: "[AVISO] El repositorio Git existente en %s sigue apuntando origin a %q. Actualízalo manualmente con: git -C %q remote set-url origin %q",
	KeyConfigWarnRemoteStillSet: "[AVISO] El repositorio Git existente en %s aún tiene configurado origin como %q.",

	// status command
	KeyStatusUsageHeader:    "Uso: agysync status [opciones]\n\nMuestra estado local vs. repositorio (solo lectura).",
	KeyStatusFlagNoIgnore:   "Ignorar temporalmente las reglas .agysyncignore en esta ejecución",
	KeyStatusMachine:        "Equipo: %s (%s)",
	KeyStatusConfig:         "Config: %s",
	KeyStatusRepoData:       "Repo datos: %s (inicializado: %v)",
	KeyStatusIgnoreFiles:    "Reglas ignore: repo=%v | local=%v",
	KeyStatusAgyRunning:     "Estado Antigravity: EN EJECUCIÓN (%s)",
	KeyStatusAgyClosed:      "Estado Antigravity: cerrado",
	KeyStatusSummary:        "Resumen: %d locales | %d en repo | %d sincronizadas",
	KeyStatusFiltered:       "  Filtrados por .agysyncignore: %d conversación(es), %d proyecto(s), %d skill(s), %d archivo(s) de personalización",
	KeyStatusStaleIgnored:   "  [AVISO] %d elemento(s) [ignore] aún conservan copias antiguas en el repo (%d conv, %d proyecto, %d personalización). Ejecuta 'agysync push --prune-ignored -p' para previsualizar su retirada.",
	KeyStatusEnabled:        "activado",
	KeyStatusDisabled:       "desactivado",
	KeyStatusCustomizations: "Personalizaciones: %d regla(s) local(es) / %d en repo | %d skill(s) locales / %d en repo | %d plugin(s) | mcp_config=%s",
	KeyStatusCustPending:    "  Pendientes personalizaciones: %d por subir | %d por bajar",
	KeyStatusPendingPrunes:  "  Eliminaciones pendientes (con pull --prune): %d conversación(es), %d proyecto(s), %d skill(s), %d archivo(s) de personalización",
	KeyStatusOnlyLocal:      "Solo locales (pendientes de push)",
	KeyStatusOnlyRepo:       "Solo en repo (pendientes de pull)",
	KeyStatusLocalNewer:     "Más recientes localmente",
	KeyStatusRepoNewer:      "Más recientes en repo",
	KeyStatusSteps:          "pasos=%d",
	KeyStatusUnmappedURIs:   "[AVISO] URIs sin raíz mapeada en config.yaml:",

	// push command
	KeyPushUsageHeader:     "Uso: agysync push [opciones]\n\nExporta conversaciones, genera Markdown y sube cambios a GitHub.",
	KeyPushFlagOnly:        "Sincronizar solo un UUID (o prefijo único)",
	KeyPushFlagPretend:      "Mostrar qué se exportaría sin escribir nada",
	KeyPushFlagNoGitPush:   "Hacer commit local en repo_path sin ejecutar git push",
	KeyPushFlagIncThinking: "Incluir bloques de razonamiento en los .md",
	KeyPushFlagForce:       "Re-exportar aunque no hayan cambiado",
	KeyPushFlagPrune:         "Eliminar del repo los elementos borrados localmente y registrar tombstones (incompatible con --only)",
	KeyPushFlagPruneIgnored:  "Retirar del repo copias previas de elementos [ignore] sin tocar archivos locales ni tombstones (incompatible con --only)",
	KeyPushFlagNoIgnore:      "Ignorar temporalmente las reglas .agysyncignore en esta ejecución",
	KeyPushFlagMessage:       "Mensaje personalizado para el commit Git",
	KeyPushErr:               "Error en push: %v",
	KeyPushGitCommitHint:     "Sugerencia: verifica que git config user.name y user.email estén configurados.",
	KeyPushCompleted:         "%sPush completado: %d exportada(s), %d sin cambios, %d proyecto(s) actualizado(s).",
	KeyPushFiltered:          "%sFiltrados por .agysyncignore: %d conversación(es), %d proyecto(s), %d skill(s), %d archivo(s) de personalización",
	KeyPushPruned:            "%sEliminados del repo: %d conversación(es), %d proyecto(s), %d skill(s), %d archivo(s) de personalización",
	KeyPushPrunedIgnored:     "%sCopias [ignore] retiradas del repo: %d conversación(es), %d proyecto(s), %d skill(s), %d archivo(s) de personalización",
	KeyPushPrunedIgnoredHint: "Nota: tus archivos locales se conservaron y no se crearon tombstones. Los commits anteriores de Git aún guardan versiones previas.",
	KeyPushCustomizations:  "%sPersonalizaciones: %d regla(s), %d archivo(s) de skills, plugins-manifest=%v, mcp=%v",
	KeyPushGitStatus:       "Git commit: %v | Git push: %v",
	KeyPushUnmappedURIs:    "[AVISO] Algunas rutas no coincidieron con 'roots' en config.yaml:",

	// pull command
	KeyPullUsageHeader:       "Uso: agysync pull [opciones]\n\nImporta conversaciones de forma aditiva (requiere Antigravity cerrado).",
	KeyPullFlagOnly:          "Importar solo un UUID (o prefijo único)",
	KeyPullFlagPretend:        "Simular pull sin modificar ~/.gemini/",
	KeyPullFlagNoBackup:      "Omitir respaldo automático pre-sync",
	KeyPullFlagForceOver:        "Sobreescribir incluso si la versión local es más reciente",
	KeyPullFlagRefreshHub:       "Eliminar agyhub_summaries_proto.pb (respaldado) para regenerar caché UI",
	KeyPullFlagPrune:            "Propagar a este equipo las eliminaciones registradas en deletions.json (protege elementos locales no subidos)",
	KeyPullFlagPruneIgnored:     "Eliminar copias locales de elementos fuera de alcance ([only]/[exclude]) tras backup pre-sync (nunca borra [ignore])",
	KeyPullFlagNoIgnore:         "Ignorar temporalmente las reglas .agysyncignore en esta ejecución",
	KeyPullErr:                  "Error en pull: %v",
	KeyPullBackupCreated:        "Backup pre-sync creado en: %s",
	KeyPullSummary:              "%sPull resumen: %d nuevas, %d actualizadas, %d omitidas.",
	KeyPullFiltered:             "%sFiltrados por .agysyncignore: %d conversación(es), %d proyecto(s), %d personalización(es)",
	KeyPullPruned:               "%sEliminados localmente: %d conversación(es), %d proyecto(s), %d personalización(es)",
	KeyPullPrunedIgnored:        "%sEliminados localmente por alcance (--prune-ignored): %d conversación(es), %d proyecto(s), %d personalización(es)",
	KeyPullNewProjects:          "%sProyectos nuevos: %d",
	KeyPullDedupProjects:        "%sProyectos deduplicados (reutilizando ID local): %d",
	KeyPullRenamedProjects:      "%sProyectos renombrados: %d",
	KeyPullPrunedProjects:       "%sProyectos eliminados: %d",
	KeyPullCustomizations:       "%sPersonalizaciones: %d nuevas, %d actualizadas, %d omitidas.",
	KeyPullCustomizationsPruned: "%sPersonalizaciones: %d nuevas, %d actualizadas, %d eliminadas, %d omitidas.",
	KeyPullHubCacheRefreshed: "Caché UI (agyhub_summaries_proto.pb) limpiado; Antigravity lo regenerará al iniciar.",
	KeyPullUnmappedURIs:      "[AVISO] Algunas rutas no coincidieron con 'roots' en config.yaml:",

	// merge-projects command
	KeyMergeUsageHeader:        "Uso: agysync merge-projects --list [opciones]\n       agysync merge-projects [opciones] <origen> <destino>\n\nLista proyectos locales o fusiona un proyecto duplicado en otro (requiere Antigravity cerrado).",
	KeyMergeFlagList:           "Listar proyectos locales con conteo de conversaciones y marcas de carpetas duplicadas (solo lectura)",
	KeyMergeFlagName:           "Renombrar el proyecto destino durante la fusión",
	KeyMergeFlagPretend:        "Simular la fusión sin modificar archivos locales ni repo_path",
	KeyMergeFlagNoBackup:       "Omitir respaldo automático pre-sync",
	KeyMergeFlagNoRepoCleanup:  "No eliminar el proyecto origen ni registrar tombstone de fusión en repo_path",
	KeyMergeArgsErr:            "merge-projects requiere <origen> y <destino> (o --list)",
	KeyMergeListArgsErr:        "merge-projects --list no acepta argumentos posicionales",
	KeyMergeErr:                "Error al fusionar proyectos: %v",
	KeyMergeNoProjects:         "No se encontraron proyectos locales en %s",
	KeyMergeProjectsHeader:     "Proyectos locales (%d):",
	KeyMergeDupHint:            "Sugerencia: los proyectos marcados [DUP] comparten la misma carpeta. Ejecuta 'agysync merge-projects -p <origen> <destino>' para simular la fusión.",
	KeyMergeConvsCount:         "%d conv(s)",
	KeyMergeBackupCreated:      "Backup pre-sync creado en: %s",
	KeyMergeSummary:            "%sFusionado %s (%s) -> %s (%s): %d conversación(es) movida(s).",
	KeyMergeRenamed:            "%sProyecto destino renombrado: %s -> %s",
	KeyMergeHubCacheRefreshed:  "Caché UI (agyhub_summaries_proto.pb) limpiado; Antigravity lo regenerará al iniciar.",
	KeyMergeRepoCleaned:        "%sLimpieza en repo: origen eliminado=%v | tombstone de fusión=%v",
	KeyMergeNextPushHint:       "Siguiente paso: ejecuta 'agysync push' para actualizar el repositorio de respaldo y el archivo Markdown.",
	KeyMergeErrAgyRunning:      "Antigravity está en ejecución (%s). Ciérralo por completo antes de ejecutar merge-projects para evitar corrupción en SQLite",
	KeyMergeErrProjectNotFound: "no se encontró ningún proyecto local que coincida con %q",
	KeyMergeErrProjectAmbiguous: "el selector %q coincide con %d proyectos (%s); especifica más caracteres o el ID completo",
	KeyMergeErrSameProject:     "el origen y el destino apuntan al mismo proyecto (%s)",

	// ignore command
	KeyIgnoreUsageHeader: `Uso: agysync ignore <acción> [opciones]

Gestiona reglas .agysyncignore compartidas (repo) y locales opcionales.

Acciones:
  init      Crea una plantilla comentada de .agysyncignore
  path      Imprime la ruta exacta de .agysyncignore (stdout sin formato)
  show      Muestra el entorno activo y las reglas parseadas con número de línea
  check     Evalúa qué regla coincide con cada proyecto, conversación, skill o archivo
  edit      Abre .agysyncignore en $VISUAL/$EDITOR y valida la sintaxis al salir

Ejecuta "agysync ignore <acción> --help" para ver detalles de cada acción.`,
	KeyIgnoreInitUsageHeader:  "Uso: agysync ignore init [opciones]\n\nCrea una plantilla comentada de .agysyncignore en el repo o en el directorio local de config.",
	KeyIgnorePathUsageHeader:  "Uso: agysync ignore path [opciones]\n\nImprime la ruta resuelta del archivo .agysyncignore compartido o local.",
	KeyIgnoreShowUsageHeader:  "Uso: agysync ignore show [opciones]\n\nMuestra el entorno efectivo y las reglas activas con archivo:línea.",
	KeyIgnoreCheckUsageHeader: "Uso: agysync ignore check [opciones] [filtro...]\n\nEvalúa las reglas .agysyncignore sobre proyectos, conversaciones, skills y archivos.\nUsa --os, --machine o --tag para simular otro entorno.",
	KeyIgnoreEditUsageHeader:  "Uso: agysync ignore edit [opciones]\n\nAbre .agysyncignore en $VISUAL o $EDITOR y valida la sintaxis al salir.",
	KeyIgnoreUnknownAction:    "Acción de ignore desconocida: %q",
	KeyIgnoreFlagLocal:        "Apuntar al .agysyncignore local opcional junto a config.yaml (nunca se sube a Git)",
	KeyIgnoreFlagForce:        "Sobreescribir un archivo .agysyncignore existente",
	KeyIgnoreFlagOS:           "Simular un sistema operativo (linux, macos/darwin, windows/win, freebsd, openbsd, netbsd, dragonfly)",
	KeyIgnoreFlagMachine:      "Simular un valor de machine_name",
	KeyIgnoreFlagTag:          "Simular etiqueta(s) de equipo (separadas por coma o repetibles)",
	KeyIgnoreFlagAll:          "Mostrar también los elementos incluidos además de los filtrados o ignorados",
	KeyIgnoreArgsErr:          "argumento(s) posicional(es) inesperado(s) para ignore %s",
	KeyIgnoreFileExists:       "El archivo %s ya existe. Usa --force para sobreescribir.",
	KeyIgnoreCreated:          "Plantilla creada: %s",
	KeyIgnoreNotFound:         "No se encontró .agysyncignore en %s (ejecuta 'agysync ignore init%s' para crearlo)",
	KeyIgnoreEnvHeader:        "Entorno: os=%s | familias=%s | máquina=%s | tags=%s",
	KeyIgnoreFileHeader:       "Archivo de reglas: %s (%d regla(s))",
	KeyIgnoreNoRules:          "No hay reglas .agysyncignore activas.",
	KeyIgnoreCheckHeader:      "Evaluando %d regla(s) para os=%s máquina=%s tags=%s:",
	KeyIgnoreCheckNoMatches:   "Ningún elemento coincidió con el filtro (usa --all para incluir elementos sin cambios).",
	KeyIgnoreCheckStaleHint:   "[AVISO] %d elemento(s) [ignore] aún existen en el repo ([in-repo]). Ejecuta 'agysync push --prune-ignored -p' para previsualizar su retirada.",
	KeyIgnoreInvalidOS:        "SO no soportado %q (soportados: linux, macos/darwin, windows/win, freebsd, openbsd, netbsd, dragonfly, solaris, illumos, aix, plan9, android)",
	KeyIgnoreEditValidated:    "Sintaxis válida: %s (%d regla(s))",
	KeyIgnoreEditInvalid:      "Error de sintaxis tras editar: %v",
	KeyIgnoreEditErr:          "Error al abrir el editor %q: %v",
	KeyIgnoreActionOutOfScope: "fuera de alcance para este entorno",
	KeyIgnoreActionIgnore:     "ignorado en todos los entornos ([ignore])",
	KeyIgnoreActionInclude:    "incluido",
	KeyIgnoreInheritedFrom:    "heredado de %s",
	KeyIgnoreInRepoTag:        "[in-repo]",

	// export-md command
	KeyExportUsageHeader:     "Uso: agysync export-md [opciones]\n\nExporta conversaciones locales a archivos Markdown legibles.",
	KeyExportFlagOut:         "Directorio de salida para archivos Markdown",
	KeyExportFlagOnly:        "Exportar solo un UUID (o prefijo único)",
	KeyExportFlagIncThinking: "Incluir bloques de razonamiento",
	KeyExportFlagNoIgnore:    "Ignorar temporalmente las reglas .agysyncignore en esta ejecución",
	KeyExportErr:             "Error exportando Markdown: %v",
	KeyExportDone:            "Exportados %d archivo(s) Markdown en %s",

	// restore-backup command
	KeyBackupUsageHeader:     "Uso: agysync restore-backup [opciones] [list | <timestamp> | latest]\n\nLista o restaura un respaldo automático pre-sync.",
	KeyBackupFlagKeepCreated: "Mantener archivos nuevos creados durante ese pull",
	KeyBackupErrList:         "Error listando backups: %v",
	KeyBackupNoneFound:       "No hay backups pre-sync en %s",
	KeyBackupAvailable:       "Backups disponibles en %s:",
	KeyBackupItem:            "  - %s  (%s, %d elementos)",
	KeyBackupErrAgyRunning:   "Error: Antigravity está en ejecución (%s). Ciérralo antes de restaurar.",
	KeyBackupErrNoneToRest:   "Error: no hay backups disponibles para restaurar.",
	KeyBackupErrRestore:      "Error restaurando %s: %v",
	KeyBackupRestored:        "Respaldo restaurado exitosamente desde %s",

	// doctor command
	KeyDoctorUsageHeader:   "Uso: agysync doctor [opciones]\n\nVerifica dependencias, integridad SQLite, rutas y acceso remoto.",
	KeyDoctorTagOK:         "[OK]     ",
	KeyDoctorTagWarn:       "[AVISO]  ",
	KeyDoctorTagError:      "[ERROR]  ",
	KeyDoctorGitErr:        "git: %v",
	KeyDoctorGitOK:         "git instalado: %s",
	KeyDoctorCfgErr:        "config: %v",
	KeyDoctorCfgOK:         "config cargada: %s (máquina=%s, idioma=%s)",
	KeyDoctorLangInvalid:   "idioma no soportado %q en config.yaml; usando %s (soportados: en, es, auto)",
	KeyDoctorColorInvalid:  "modo de color no soportado %q en config.yaml; usando %s (soportados: auto, always, never)",
	KeyDoctorAgyDirMissing: "antigravity_dir no encontrado: %s",
	KeyDoctorAgyDirOK:      "antigravity_dir: %s",
	KeyDoctorDaemonErr:     "no se pudo comprobar daemon: %v",
	KeyDoctorDaemonRunning: "Antigravity está ejecutándose (%s) — ciérralo antes de hacer pull",
	KeyDoctorDaemonClosed:  "Antigravity cerrado (listo para push o pull)",
	KeyDoctorSumDBErr:      "conversation_summaries.db: %v",
	KeyDoctorSumDBReadErr:  "leer conversation_summaries.db: %v",
	KeyDoctorSumDBOK:       "conversation_summaries.db íntegra (%d conversaciones)",
	KeyDoctorURIsUnmapped:  "%d URI(s) sin raíz en config.yaml (ej: %s)",
	KeyDoctorURIsOK:        "todas las URIs de workspace coinciden con 'roots'",
	KeyDoctorSumDBMissing:  "conversation_summaries.db aún no existe en %s",
	KeyDoctorConvDBCorrupt: "DB corrupta %s: %v",
	KeyDoctorConvDBOK:      "conversaciones SQLite verificadas: %d/%d íntegras",
	KeyDoctorCustOK:        "personalizaciones globales: reglas=%v | skills=%d (%s) | plugins=%d | mcp_config=%s",
	KeyDoctorIgnoreOK:      ".agysyncignore válido (%s): %s (%d regla(s))",
	KeyDoctorIgnoreErr:     ".agysyncignore inválido (%s): %v",
	KeyDoctorIgnoreMissing: ".agysyncignore (%s): no configurado (%s)",
	KeyDoctorRemoteErr:     "remoto Git no accesible (%s): %v",
	KeyDoctorRemoteOK:      "conexión remota GitHub verificada (%s)",
	KeyDoctorNoOrigin:      "repo local sin remoto 'origin': %s",
	KeyDoctorRepoNotCloned: "repo_path aún no clonado: %s (se clonará en el primer push/pull)",

	// man command
	KeyManUsageHeader: "Uso: agysync man [opciones]\n\nMuestra la página de manual agysync(1) embebida formateada en terminales\ninteractivas (con man(1) si existe, o renderizador y paginador integrado en\nWindows), o imprime roff crudo en pipes, redirecciones o con --raw.",
	KeyManFlagRaw:     "Imprimir el código roff crudo en stdout sin formatear ni paginar",
	KeyManArgsErr:     "man no acepta argumentos posicionales",
	KeyManViewerErr:   "Error al ejecutar el visor man: %v",

	// ui command
	KeyUIUsageHeader:     "Uso: agysync ui [opciones]\n\nInicia la interfaz web local embebida únicamente en 127.0.0.1.",
	KeyUIFlagPort:        "Puerto TCP local en 127.0.0.1 (0 = puerto efímero aleatorio)",
	KeyUIFlagNoOpen:      "No abrir el navegador predeterminado automáticamente",
	KeyUIInvalidPort:     "puerto inválido %d (rango esperado 0-65535)",
	KeyUIArgsErr:         "ui no acepta argumentos posicionales",
	KeyUIListening:       "Interfaz web de agysync escuchando en: %s (pulsa Ctrl+C para salir)",
	KeyUIOpenBrowserWarn: "No se pudo abrir el navegador automáticamente: %v",
	KeyUIShuttingDown:    "Cerrando interfaz web...",

	// internal/safety
	KeyDaemonActivePID:  "proceso activo con PID %d (%s)",
	KeyDaemonActivePort: "puerto local %d activo (%s)",

	// internal/syncer
	KeySyncVerifyProcessErr:    "verificar procesos de Antigravity: %w",
	KeySyncAntigravityRunning:  "Antigravity está en ejecución (%s). Ciérralo por completo antes de ejecutar pull para evitar corrupción en SQLite",
	KeySyncCreateBackupErr:     "crear backup pre-sync: %w",
	KeySyncUUIDNotFound:        "no se encontró ninguna conversación que coincida con %q",
	KeySyncUUIDAmbiguous:       "el prefijo %q coincide con %d conversaciones (%s); especifica más caracteres",
	KeySyncPruneWithOnlyErr:    "--prune / --prune-ignored no puede combinarse con --only",
	KeySyncBrainOversized:      "[aviso] archivo omitido por tamaño (%.1f MB > límite): %s",
	KeySyncReasonNew:           "nueva conversación",
	KeySyncReasonForced:        "forzado (--force-overwrite)",
	KeySyncReasonLocalDBNoSum:  "existe .db local sin summary (usa --force-overwrite para reemplazar)",
	KeySyncReasonRemoteNewer:   "remota más reciente",
	KeySyncReasonLocalNewer:    "local más reciente",
	KeySyncReasonSameDateSteps: "misma fecha, remota tiene más pasos (%d > %d)",
	KeySyncReasonMetaChanged:   "título o anotación modificada",
	KeySyncReasonProjectMerged: "proyecto fusionado",
	KeySyncReasonUnchanged:     "sin cambios",
	KeySyncReasonRemoteSteps:   "remota tiene más pasos",
	KeySyncReasonKeepLocal:     "conservando versión local",
	KeySyncReasonPruned:        "eliminada en el repo (--prune)",

	// internal/customizations
	KeyCustSkippedOversized:  "[aviso] personalización omitida por tamaño (%.1f MB > límite): %s",
	KeyCustReasonNewFile:     "nuevo archivo",
	KeyCustReasonReadErr:     "error leyendo local: %v",
	KeyCustReasonUnchanged:   "sin cambios",
	KeyCustReasonForced:      "forzado (--force-overwrite)",
	KeyCustReasonRemoteNewer: "remoto más reciente",
	KeyCustReasonLocalNewer:  "local más reciente",
	KeyCustReasonPruned:      "eliminado en el repo (--prune)",

	// internal/projects
	KeyProjReasonLocalNewer: "el proyecto local es más reciente",

	// progress spinner phases
	KeyProgressGitPrepare:           "Preparando repositorio Git...",
	KeyProgressGitPull:              "Obteniendo cambios remotos...",
	KeyProgressGitCommit:            "Creando commit en Git...",
	KeyProgressGitPush:              "Subiendo cambios al remoto Git...",
	KeyProgressScanLocal:            "Escaneando conversaciones locales...",
	KeyProgressScanRepo:             "Escaneando conversaciones del repositorio...",
	KeyProgressPushStarting:         "Iniciando push...",
	KeyProgressPushExporting:        "Exportando conversaciones",
	KeyProgressPushPruning:          "Verificando conversaciones eliminadas...",
	KeyProgressPushCustomizations:   "Sincronizando personalizaciones globales...",
	KeyProgressPushProjects:         "Sincronizando proyectos...",
	KeyProgressPullStarting:         "Iniciando pull...",
	KeyProgressPullPlanning:         "Comparando estado local y remoto...",
	KeyProgressCreatingBackup:       "Creando respaldo pre-sync...",
	KeyProgressPullProjects:         "Combinando proyectos...",
	KeyProgressPullImporting:        "Importando conversaciones",
	KeyProgressPullMergingDB:        "Actualizando base de datos de resúmenes...",
	KeyProgressPullPruning:          "Eliminando conversaciones borradas...",
	KeyProgressPullCustomizations:   "Aplicando personalizaciones globales...",
	KeyProgressStatusStarting:       "Consultando estado de sincronización...",
	KeyProgressStatusCustomizations: "Inspeccionando personalizaciones globales...",
	KeyProgressExportStarting:       "Preparando exportación a Markdown...",
	KeyProgressExportingMD:          "Exportando Markdown",
	KeyProgressRestoringBackup:      "Restaurando respaldo pre-sync...",
	KeyProgressCheckingSummaries:    "Verificando conversation_summaries.db...",
	KeyProgressCheckingConvDBs:      "Verificando bases de datos de conversaciones",
	KeyProgressCheckingRemote:       "Verificando conectividad con remoto Git...",
	KeyProgressMergeStarting:        "Iniciando fusión de proyectos...",
	KeyProgressMergePlanning:        "Resolviendo proyectos y conversaciones...",
	KeyProgressMergeConvs:           "Reasignando conversaciones",
	KeyProgressMergeProjects:        "Actualizando archivos de proyectos...",
}
