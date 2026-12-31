import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from voice_embed import pick_chunks, pick_clip


def test_long_turns_are_split_and_short_ones_dropped():
    assert pick_chunks([(0, 12), (20, 20.5), (30, 32)]) == [(0, 5), (5, 10), (10, 12), (30, 32)]


def test_only_the_longest_chunks_are_kept_in_time_order():
    assert pick_chunks([(0, 2), (10, 15), (20, 23)], limit=2) == [(10, 15), (20, 23)]


def test_no_usable_speech():
    assert pick_chunks([(0, 0.4)]) == []


def test_clip_is_the_start_of_the_longest_turn():
    assert pick_clip([(0, 3), (10, 30)]) == (10, 18)
    assert pick_clip([(0, 3)]) == (0, 3)
