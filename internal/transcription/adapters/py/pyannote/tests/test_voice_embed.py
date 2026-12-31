import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from voice_embed import pick_chunks


def test_long_turns_are_split_and_short_ones_dropped():
    assert pick_chunks([(0, 12), (20, 20.5), (30, 32)]) == [(0, 5), (5, 10), (10, 12), (30, 32)]


def test_only_the_longest_chunks_are_kept_in_time_order():
    assert pick_chunks([(0, 2), (10, 15), (20, 23)], limit=2) == [(10, 15), (20, 23)]


def test_no_usable_speech():
    assert pick_chunks([(0, 0.4)]) == []


def test_chunks_come_from_the_whole_recording():
    chunks = pick_chunks([(0, 100), (500, 501), (900, 1000)], limit=4)
    assert chunks == [(25, 30), (75, 80), (925, 930), (975, 980)]
