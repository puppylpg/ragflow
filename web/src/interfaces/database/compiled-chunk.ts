export interface CompiledChunk {
  id: string;
  compile_kwd: string;
  type_kwd?: string;
  scope_kwd?: string;
  content_with_weight: string;
  docnm_kwd?: string;
  available_int?: number;
  entity_type_kwd?: string;
  from_entity_kwd?: string;
  to_entity_kwd?: string;
  slug_kwd?: string;
  source_doc_ids?: string[];
}

export interface ChunkSource {
  id: string;
  doc_id: string;
  docnm_kwd?: string;
  content_with_weight: string;
  chunk_order_int?: number;
}

export interface CompiledChunkDetail {
  chunk: CompiledChunk;
  sources: ChunkSource[];
  vector_dimensions?: number[];
  offset: number;
  limit: number;
  total: number;
}
