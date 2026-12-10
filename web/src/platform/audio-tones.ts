export const BUILTIN_SOUND_TONES = ["chime", "ding", "pulse", "soft"] as const;

export type BuiltInSoundTone = (typeof BUILTIN_SOUND_TONES)[number];

interface ToneNote {
  readonly offset: number;
  readonly duration: number;
  readonly frequency: number;
  readonly gain: number;
  readonly type: OscillatorType;
  readonly attack?: number;
  readonly harmonic?: {
    readonly ratio: number;
    readonly gain: number;
    readonly type?: OscillatorType;
  };
}

/**
 * Synthesized built-in alert tones (every sequence finishes well under 2 s).
 * Short attack ramps avoid click artifacts; exponential decays give a natural
 * bell/marimba tail without bundling audio assets or making network requests.
 */
const TONE_SEQUENCES: Record<BuiltInSoundTone, readonly ToneNote[]> = {
  chime: [
    {
      offset: 0,
      duration: 0.24,
      frequency: 1046.5, // C6
      gain: 0.34,
      type: "sine",
      attack: 0.008,
      harmonic: { ratio: 2, gain: 0.08, type: "sine" },
    },
    {
      offset: 0.14,
      duration: 0.42,
      frequency: 1318.51, // E6
      gain: 0.38,
      type: "sine",
      attack: 0.008,
      harmonic: { ratio: 2, gain: 0.09, type: "sine" },
    },
  ],
  ding: [
    {
      offset: 0,
      duration: 0.48,
      frequency: 880, // A5
      gain: 0.4,
      type: "sine",
      attack: 0.006,
      harmonic: { ratio: 1.5, gain: 0.1, type: "triangle" },
    },
  ],
  pulse: [
    {
      offset: 0,
      duration: 0.095,
      frequency: 1318.51, // E6
      gain: 0.32,
      type: "triangle",
      attack: 0.005,
    },
    {
      offset: 0.15,
      duration: 0.095,
      frequency: 1318.51,
      gain: 0.32,
      type: "triangle",
      attack: 0.005,
    },
    {
      offset: 0.3,
      duration: 0.14,
      frequency: 1567.98, // G6
      gain: 0.36,
      type: "triangle",
      attack: 0.005,
    },
  ],
  soft: [
    {
      offset: 0,
      duration: 0.22,
      frequency: 392, // G4
      gain: 0.34,
      type: "sine",
      attack: 0.015,
    },
    {
      offset: 0.16,
      duration: 0.34,
      frequency: 587.33, // D5
      gain: 0.36,
      type: "sine",
      attack: 0.015,
    },
  ],
};

/** Returns the total synthesized duration in seconds for a built-in tone. */
export function builtInToneDurationSeconds(tone: BuiltInSoundTone): number {
  let maxEnd = 0;
  for (const note of TONE_SEQUENCES[tone]) {
    const end = note.offset + note.duration;
    if (end > maxEnd) maxEnd = end;
  }
  return maxEnd;
}

/** Synthesizes a built-in tone into `destination` on `ctx` and returns active sources. */
export function scheduleBuiltInTone(
  ctx: AudioContext,
  destination: AudioNode,
  tone: BuiltInSoundTone,
): AudioScheduledSourceNode[] {
  const startBase = ctx.currentTime + 0.005;
  const sources: AudioScheduledSourceNode[] = [];
  for (const note of TONE_SEQUENCES[tone]) {
    const noteStart = startBase + note.offset;
    const attack = Math.min(note.attack ?? 0.008, note.duration * 0.3);
    const noteEnd = noteStart + note.duration;

    const env = ctx.createGain();
    env.gain.setValueAtTime(0.0001, noteStart);
    env.gain.linearRampToValueAtTime(note.gain, noteStart + attack);
    env.gain.exponentialRampToValueAtTime(0.0001, noteEnd);
    env.connect(destination);

    const osc = ctx.createOscillator();
    osc.type = note.type;
    osc.frequency.setValueAtTime(note.frequency, noteStart);
    osc.connect(env);
    osc.start(noteStart);
    osc.stop(noteEnd + 0.01);
    sources.push(osc);

    if (note.harmonic) {
      const harmonicEnv = ctx.createGain();
      harmonicEnv.gain.setValueAtTime(0.0001, noteStart);
      harmonicEnv.gain.linearRampToValueAtTime(
        note.harmonic.gain,
        noteStart + attack,
      );
      harmonicEnv.gain.exponentialRampToValueAtTime(0.0001, noteEnd);
      harmonicEnv.connect(destination);

      const harmonicOsc = ctx.createOscillator();
      harmonicOsc.type = note.harmonic.type ?? "sine";
      harmonicOsc.frequency.setValueAtTime(
        note.frequency * note.harmonic.ratio,
        noteStart,
      );
      harmonicOsc.connect(harmonicEnv);
      harmonicOsc.start(noteStart);
      harmonicOsc.stop(noteEnd + 0.01);
      sources.push(harmonicOsc);
    }
  }
  return sources;
}
