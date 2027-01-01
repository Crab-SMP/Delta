"""A player who was never on the server has no tag record: marking them as Java must wait until they have a first tag.

Run: python3 plugin/tests/test_editions_new_player.py [path to another editions.py]
"""
import importlib.util
import sys
import types
from pathlib import Path

event = types.ModuleType("endstone.event")
event.event_handler = lambda fn=None, **_kw: fn if callable(fn) else (lambda f: f)
event.EventPriority = types.SimpleNamespace(LOWEST=0)
event.PlayerJoinEvent = event.PlayerLoginEvent = event.PlayerQuitEvent = object
sys.modules["endstone"] = types.ModuleType("endstone")
sys.modules["endstone.event"] = event

SOURCE = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).parents[1] / "src/endstone_delta/editions.py"
spec = importlib.util.spec_from_file_location("editions", SOURCE)
editions = importlib.util.module_from_spec(spec)
spec.loader.exec_module(editions)


class Player:
    """The tag record as Endstone 0.11.18 keeps it (actor.cpp, tag_registry.h)."""

    def __init__(self, name, tags=None):
        self.name, self.xuid, self.unique_id = name, "1", "u"
        self.record, self.broken = tags, False

    @property
    def scoreboard_tags(self):
        if self.broken:
            raise RuntimeError("bad_optional_access")
        return list(self.record or [])

    def add_scoreboard_tag(self, tag):
        if self.record is None:
            self.broken = True
        if self.broken:
            raise RuntimeError("bad_optional_access")
        self.record.append(tag)

    def remove_scoreboard_tag(self, tag):
        self.record.remove(tag)


def run(player, java):
    server = types.SimpleNamespace(online_players=[player])
    plugin = types.SimpleNamespace(server=server, logger=types.SimpleNamespace(info=print, warning=print))
    native = types.SimpleNamespace(call=lambda *_a, **_k: [])
    e = editions.Editions(plugin, native, set())
    e.login_seen(player.name, player.xuid, java, True)
    at = types.SimpleNamespace(player=player)
    for step in (e.on_login, e.on_join):
        try:
            step(at)
        except RuntimeError as err:
            print(f"   {step.__name__} threw {err}")
        e.send_away()
    if player.record is None:
        player.record = ["device:Android"]  # Crab Engine gives the first tag after the spawn
    e.send_away()
    return e


failed = 0


def check(what, ok):
    global failed
    failed += not ok
    print("ok  " if ok else "FAIL", what)


new = Player("_New")
e = run(new, True)
check("a new Java player's tags stay readable", not new.broken)
check("a new Java player is marked once they have a tag", not new.broken and new.record.count(editions.TAG) == 1)
check("nobody is left waiting", not getattr(e, "_untagged", ()))
old = Player("Linked", ["rank:x"])
run(old, True)
check("a returning player is marked at login", old.record == ["rank:x", editions.TAG])
back = Player("Linked", ["rank:x", editions.TAG])
run(back, False)
check("the mark goes when they come back on Bedrock", back.record == ["rank:x"])
bedrock = Player("Fresh")
run(bedrock, False)
check("a new Bedrock player is left alone", not bedrock.broken and bedrock.record == ["device:Android"])
sys.exit(bool(failed))
