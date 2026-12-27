package frameworks

const ControlTextSizeSQL = `greatest(coalesce(octet_length(t.title_original),0)::bigint+coalesce(octet_length(t.body),0)
 +coalesce(octet_length(array_to_string(t.notes,'')),0)+coalesce(octet_length(array_to_string(t.tables,'')),0),
 coalesce(cardinality(t.notes),0)::bigint+coalesce(cardinality(t.tables),0))`
