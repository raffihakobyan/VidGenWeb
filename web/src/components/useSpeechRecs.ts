// usable-записи речи (для селектов голоса).
import { useEffect, useState } from 'react';
import { speechRecords, type ProviderRecord } from '../api/pricing';

export function useSpeechRecs(): ProviderRecord[] {
  const [recs, setRecs] = useState<ProviderRecord[]>([]);
  useEffect(() => {
    speechRecords()
      .then(setRecs)
      .catch(() => {});
  }, []);
  return recs;
}
