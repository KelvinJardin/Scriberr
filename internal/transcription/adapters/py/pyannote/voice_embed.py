#!/usr/bin/env python3
"""
Make one voiceprint (a unit-length embedding) for each speaker of a recording.

Input (JSON file):  {"jobs": [{"audio": path, "speakers": {label: [[start, end], ...]}}]}
Output (JSON file): {"jobs": [{"speakers": {label: {"embedding": [...], "seconds": float,
                               "clip_start": float, "clip_end": float}}}]}
"""

import argparse
import json
import os
import subprocess
import sys

SAMPLE_RATE = 16000
CHUNK_SECONDS = 5.0  # length of the audio pieces that are embedded and averaged
MIN_CHUNK_SECONDS = 1.0
MAX_CHUNKS = 24  # two minutes of speech is enough for a stable voiceprint
CLIP_SECONDS = 8.0


def pick_chunks(turns, chunk=CHUNK_SECONDS, shortest=MIN_CHUNK_SECONDS, limit=MAX_CHUNKS):
    """Split speaking turns into pieces and keep the longest, in time order."""
    pieces = []
    for start, end in turns:
        while end - start >= shortest:
            stop = min(end, start + chunk)
            pieces.append((start, stop))
            start = stop
    pieces.sort(key=lambda p: p[0] - p[1])
    return sorted(pieces[:limit])


def pick_clip(turns, longest=CLIP_SECONDS):
    """The start of the longest turn: what a person hears when they name the voice."""
    start, end = max(turns, key=lambda t: t[1] - t[0])
    return start, min(end, start + longest)


def load_audio(path):
    import numpy as np

    raw = subprocess.run(
        ["ffmpeg", "-nostdin", "-v", "error", "-i", path, "-ac", "1", "-ar", str(SAMPLE_RATE), "-f", "s16le", "-"],
        check=True, stdout=subprocess.PIPE,
    ).stdout
    return np.frombuffer(raw, dtype=np.int16).astype("float32") / 32768.0


def embed_speaker(model, audio, turns):
    import numpy as np
    import torch

    total, seconds = None, 0.0
    for start, end in pick_chunks(turns):
        wave = audio[int(start * SAMPLE_RATE):int(end * SAMPLE_RATE)]
        if len(wave) < MIN_CHUNK_SECONDS * SAMPLE_RATE:
            continue
        vector = model(torch.from_numpy(wave.copy())[None, None])[0]
        norm = np.linalg.norm(vector)
        if not np.isfinite(norm) or norm == 0:
            continue
        weight = len(wave) / SAMPLE_RATE
        total = vector / norm * weight + (0 if total is None else total)
        seconds += weight
    if total is None:
        return None
    clip_start, clip_end = pick_clip(turns)
    return {
        "embedding": [round(float(x), 6) for x in total / np.linalg.norm(total)],
        "seconds": round(seconds, 2),
        "clip_start": round(clip_start, 2),
        "clip_end": round(clip_end, 2),
    }


def load_model(token):
    import torch
    from pyannote.audio import Pipeline
    from pyannote.audio.core.task import Problem, Resolution, Specifications

    # PyTorch 2.6+ loads only allowlisted classes (same as pyannote_diarize.py).
    torch.serialization.add_safe_globals([Specifications, Problem, Resolution])
    pipeline = Pipeline.from_pretrained("pyannote/speaker-diarization-community-1", token=token)
    if pipeline is None:
        sys.exit("Could not load the speaker model. Is HF_TOKEN set, and are the model terms accepted?")
    return pipeline._embedding


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("request")
    parser.add_argument("--output", required=True)
    args = parser.parse_args()

    with open(args.request) as f:
        jobs = json.load(f)["jobs"]
    model = load_model(os.environ.get("HF_TOKEN"))

    results = []
    for job in jobs:
        speakers = {}
        try:
            audio = load_audio(job["audio"])
        except (OSError, subprocess.CalledProcessError) as error:
            print(f"Could not read {job['audio']}: {error}", file=sys.stderr)
            results.append({"speakers": speakers, "error": "audio not readable"})
            continue
        for label, turns in job["speakers"].items():
            voice = embed_speaker(model, audio, turns)
            if voice:
                speakers[label] = voice
        results.append({"speakers": speakers})

    with open(args.output, "w") as f:
        json.dump({"jobs": results}, f)


if __name__ == "__main__":
    main()
