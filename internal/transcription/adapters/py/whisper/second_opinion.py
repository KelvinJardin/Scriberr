#!/usr/bin/env python3
"""Hear short parts of recordings again with Whisper.

Input:  {"model": "medium.en", "parts": [{"audio": path, "start": s, "end": s}]}
Output: {"parts": ["what Whisper heard", ...]} in the same order.
"""
import argparse
import json
import subprocess

import numpy as np
from faster_whisper import WhisperModel

SAMPLE_RATE = 16000


def load_part(part):
    raw = subprocess.run(
        ["ffmpeg", "-nostdin", "-v", "error", "-ss", f"{part['start']:.2f}", "-t", f"{part['end'] - part['start']:.2f}",
         "-i", part["audio"], "-vn", "-ac", "1", "-ar", str(SAMPLE_RATE), "-f", "s16le", "-"],
        capture_output=True, check=True,
    ).stdout
    return np.frombuffer(raw, np.int16).astype(np.float32) / 32768


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("request")
    parser.add_argument("--output", required=True)
    parser.add_argument("--threads", type=int, default=8)
    args = parser.parse_args()
    with open(args.request) as f:
        request = json.load(f)
    model = WhisperModel(request["model"], device="cpu", compute_type="int8", cpu_threads=args.threads)
    heard = []
    for part in request["parts"]:
        segments, _ = model.transcribe(load_part(part), language="en", beam_size=5, condition_on_previous_text=False)
        heard.append(" ".join(s.text.strip() for s in segments))
    with open(args.output, "w") as f:
        json.dump({"parts": heard}, f)


if __name__ == "__main__":
    main()
