import { getCompiledChunk } from '@/services/knowledge-service';
import { useQuery } from '@tanstack/react-query';

const pageSize = 5;
const compiledChunkKeys = {
  detail: (datasetId: string, chunkId: string, offset: number) =>
    ['compiled-chunk', datasetId, chunkId, offset, pageSize] as const,
};

export function useCompiledChunk(
  datasetId: string,
  chunkId: string,
  offset: number,
) {
  return useQuery({
    queryKey: compiledChunkKeys.detail(datasetId, chunkId, offset),
    queryFn: () => getCompiledChunk(datasetId, chunkId, offset, pageSize),
    enabled: !!datasetId && !!chunkId,
    retry: false,
    staleTime: 30_000,
    gcTime: 0,
  });
}
