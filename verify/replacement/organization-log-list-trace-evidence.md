# Correlación REST de registros de log por traza

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). GoodSentry `2ed97026170a4f217d1ed753d1c237855154143c` devolvió HTTP 422 con un UUID de traza válido y conservó el resultado sin filtro.
- Se verificaron UUID canónicos, mayúsculas, forma compacta, parámetro vacío y última ocurrencia, UUID sin coincidencia, registros sin traza e intersección con nivel, proyecto y recursos. La selección conservó el cursor, el conteo de la primera página y el aislamiento de otra organización con la misma traza.
- GoodSentry `sha256:5e1a18d56df194126b1a0221342c43472e9f98af5cd04c8b069d2e3e19e77597` continuó un cursor de GlitchTip, leyó registros anteriores y escribió registros por el DSN original. GlitchTip continuó el cursor de GoodSentry y devolvió la misma selección en la misma PostgreSQL y URL. Go, análisis estático y smoke nativo aprobados.
