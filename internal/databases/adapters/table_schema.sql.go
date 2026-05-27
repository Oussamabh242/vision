package adapters

var tableSchema = `SELECT jsonb_build_object(
    'table', $1::text,
    'columns', (
        SELECT jsonb_agg(
            jsonb_build_object(
                'name', c.column_name,
                'type', c.data_type,
                'nullable', c.is_nullable = 'YES',
                'is_pk', COALESCE(pk.primary_key, false)
            )
            ORDER BY c.ordinal_position
        )
        FROM information_schema.columns c
        LEFT JOIN (
            SELECT kcu.column_name, true as primary_key
            FROM information_schema.key_column_usage kcu
            JOIN information_schema.table_constraints tc 
                ON kcu.constraint_name = tc.constraint_name
            WHERE tc.constraint_type = 'PRIMARY KEY' 
                AND tc.table_name = $1::text
                AND tc.table_schema = 'public'
        ) pk ON c.column_name = pk.column_name
        WHERE c.table_name = $1::text AND c.table_schema = 'public'
    ),
    'foreign_keys', (
        SELECT COALESCE(jsonb_agg(
            jsonb_build_object(
                'column', kcu.column_name,
                'references', ccu.table_name || '.' || ccu.column_name
            )
        ), '[]'::jsonb)
        FROM information_schema.key_column_usage kcu
        JOIN information_schema.referential_constraints rc 
            ON kcu.constraint_name = rc.constraint_name
        JOIN information_schema.constraint_column_usage ccu 
            ON rc.unique_constraint_name = ccu.constraint_name
        WHERE kcu.table_name = $1::text AND kcu.table_schema = 'public'
    )
) as schema;`

var searchTables = `
SELECT table_name
FROM information_schema.tables 
WHERE table_schema = 'public'
AND (
    table_name ILIKE '%' || $1 || '%'
    OR EXISTS (
        SELECT 1 FROM information_schema.columns c
        WHERE c.table_name = tables.table_name
        AND c.table_schema = 'public'
        AND c.column_name ILIKE '%' || $1 || '%'
    )
)
ORDER BY table_name
LIMIT 10;
`
