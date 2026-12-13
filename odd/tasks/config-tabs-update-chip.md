# Config tabs + unified update chip

Redesign /configuration (Ajustes de Node-RED) per artboard design/ajustes-node-red/01-tabs-unificadas.html
and add a global update indicator per 04-avisos-actualizacion.html. Artboards 02 and 03 are alternatives not chosen.

## Specs

- S1: Configuration page shows one panel at a time: "Presets curados" and the settings.js editor become tabs of the same tablist (separated from the form tabs), instead of blocks always visible under every tab. User words: "los dips de preset curados y para abajo. Siempre están presentes, aunque cambies de tab. Esto es bastante complicado de ver para el usuario. Demasiada información."
- S2: The configuration header shows compact stat cards like the overview page ("No tiene tantos divs chulos como en resumen"): Node-RED version, config source, editable/read-only + revision, pending changes.
- S3: A header chip signals pending updates for both Node-RED and libraries: "Que marque que hay una actualización pendiente, tanto de no de red ... pero de las bibliotecas y librerías. Eso sí que debería aparecer arriba, con un chip o algo." Clicking lists each source and links to its page.
- S4: Badges with counts in the sidebar (Node-RED section) and in the Node-RED sub-navigation (Bibliotecas, Actualizaciones). Admin only (those pages are admin-only).

## Tasks

- T1 (S1, S2) inline — config page tabs + stat cards — commit: pending
- T2 (S3, S4) inline — unified update chip + nav badges — commit: pending

## Log

- L1: "Bien implementa eso, me gusta" — after the proposal recommending artboard 01 (tabs unificadas) and the user's earlier choice "Chip unificado + badge en sidebar" (artboard 04).
- L2: Original request: "La de configuración me falta mucho ... Arriba aparecen tres tabs ... la que está peor de todos es la de ajustes de nodo de red, ya que luego tiene otros sub-tabs más abajo. Luego los dips de preset curados y para abajo. Siempre están presentes, aunque cambies de tab ... No hay ningún chip arriba. Que marque que hay una actualización pendiente ..."
- L3: Design: design/ajustes-node-red/ (01 chosen + 04; 02, 03 alternatives).
