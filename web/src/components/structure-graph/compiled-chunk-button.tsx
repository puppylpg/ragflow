import {
  CompiledChunkSheet,
  type CompiledSelection,
} from '@/components/compiled-chunk-sheet';
import { Button } from '@/components/ui/button';
import { Layers } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

export function CompiledChunkButton({
  datasetId,
  selection,
}: {
  datasetId: string;
  selection: CompiledSelection;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const handleOpen = () => setOpen(true);
  const handleClose = () => setOpen(false);

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="max-w-full gap-1.5 whitespace-normal"
        onClick={handleOpen}
      >
        <Layers className="size-4" />
        {t('knowledgeCompilation.inspectChunk')}
      </Button>
      <CompiledChunkSheet
        datasetId={datasetId}
        selection={open ? selection : null}
        onClose={handleClose}
      />
    </>
  );
}
