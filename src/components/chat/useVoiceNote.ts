import { useEffect, useRef, useState } from 'react';
import type { DraftAttachment } from '@/components/chat/AttachmentChip';
import { uploadAttachment } from '@/hooks/useAttachments';
import { useEventCallback } from '@/hooks/useEventCallback';
import {
  microphoneErrorMessage,
  MIN_VOICE_NOTE_MS,
  startVoiceRecording,
  type RecordedNote,
  type VoiceRecording,
} from '@/lib/voice-recorder';
import { showToast } from '@/lib/toast';
import { pauseAudio } from '@/stores/audio-player';

export type VoicePhase = 'idle' | 'starting' | 'recording' | 'uploading' | 'failed';
// What a finished note is for: sent at once, or added to the message being
// written, to hear it first or write something with it.
export type VoiceIntent = 'send' | 'attach';

interface VoiceNoteOptions {
  onReady: (chip: DraftAttachment, intent: VoiceIntent) => void;
  // The same, once the composer is gone: its chat was left while the note was
  // still recording or uploading.
  onReadyAfterLeaving: (chip: DraftAttachment, intent: VoiceIntent) => void;
}

// useVoiceNote records a voice note in the composer and uploads it. A note is
// never lost: a failed upload keeps it to try again, and leaving the chat
// finishes it for that chat.
export function useVoiceNote({ onReady, onReadyAfterLeaving }: VoiceNoteOptions) {
  const [phase, setPhase] = useState<VoicePhase>('idle');
  const [recording, setRecording] = useState<VoiceRecording | null>(null);
  const [intent, setIntent] = useState<VoiceIntent>('send');
  const [error, setError] = useState('');
  // The recording under way, or a finished note not uploaded yet: what there
  // is to deliver. Read outside render, by a recording that ends by itself or
  // a composer that goes.
  const recordingRef = useRef<VoiceRecording | null>(null);
  const noteRef = useRef<RecordedNote | null>(null);
  const mountedRef = useRef(false);

  const discard = useEventCallback(() => {
    recordingRef.current?.cancel();
    recordingRef.current = null;
    noteRef.current = null;
    setRecording(null);
    setPhase('idle');
  });

  const deliver = useEventCallback(async (to: VoiceIntent) => {
    const active = recordingRef.current;
    const kept = noteRef.current;
    if (!active && !kept) return;
    if (active && active.elapsedMs() < MIN_VOICE_NOTE_MS) {
      discard();
      return;
    }
    // Taken: a second press finds nothing to deliver.
    recordingRef.current = null;
    noteRef.current = null;
    setIntent(to);
    setPhase('uploading');
    /* istanbul ignore next -- one of the two is set: checked above */
    const note = active ? await active.finish() : kept!;
    try {
      const init = await uploadAttachment(note.file, { voice: note.voice });
      const chip: DraftAttachment = {
        id: init.id,
        filename: init.filename,
        contentType: init.contentType,
        size: init.size,
        progress: 1,
        voice: note.voice,
      };
      if (!mountedRef.current) {
        onReadyAfterLeaving(chip, to);
        return;
      }
      setRecording(null);
      setPhase('idle');
      onReady(to === 'attach' ? { ...chip, localURL: URL.createObjectURL(note.file) } : chip, to);
    } catch {
      if (!mountedRef.current) {
        showToast(`Your voice note couldn't be ${to === 'send' ? 'sent' : 'saved'}.`);
        return;
      }
      noteRef.current = note;
      setPhase('failed');
    }
  });

  const start = useEventCallback(async () => {
    setError('');
    setPhase('starting');
    pauseAudio();
    try {
      const started = await startVoiceRecording(() => void deliver('attach'));
      if (!mountedRef.current) {
        started.cancel();
        return;
      }
      recordingRef.current = started;
      setRecording(started);
      setPhase('recording');
    } catch (err) {
      setPhase('idle');
      setError(microphoneErrorMessage(err));
    }
  });

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      void deliver('attach');
    };
  }, [deliver]);

  return { phase, recording, intent, error, start, discard, deliver };
}
