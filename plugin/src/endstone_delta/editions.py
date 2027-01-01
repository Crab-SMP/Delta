"""Which edition a player is on. A linked Java player (core: crab_links.go) has the name and the XUID of their Bedrock
player, so nothing in the name tells: the login does (auth/hook.py reports every login). Java players carry the tag TAG
while they are on, for Crab Engine. The tag is part of the save both editions share, so every login sets it anew. The core
is told which Bedrock players are on.

Joining on one edition takes a linked player off the other: login_seen for a Bedrock login, send_away for a Java one."""
import threading

from endstone.event import (
    EventPriority,
    PlayerJoinEvent,
    PlayerLoginEvent,
    PlayerQuitEvent,
    event_handler,
)

TAG = "edition:java"


class Editions:
    def __init__(self, plugin, native, java_names: set):
        self._plugin = plugin
        self._native = native
        self._java = java_names
        self._logins = {}  # name: whether its last login was a Java one; on_login makes it count
        self._untagged = set()  # Java players without any tag yet: send_away tries again
        self._quiet = False
        self._thread = threading.get_ident()
        self._later = []  # Bedrock logins that came in on another thread than the server's

    def login_seen(self, name: str, xuid: str, java: bool, trusted: bool) -> None:
        self._logins[name] = java
        if java or not trusted or name not in self._java:
            return
        if threading.get_ident() == self._thread:
            self._to_bedrock(name, xuid)
        else:
            self._later.append((name, xuid))

    def _to_bedrock(self, name: str, xuid: str) -> None:
        for player in self._plugin.server.online_players:
            if player.name == name and xuid and str(player.xuid or "") == xuid:
                self._plugin.logger.info(f"linked accounts: {name} switches from Java to Bedrock")
                player.kick("§eYou joined on Bedrock§r\n\nYour accounts are linked, so you switched over.")

    def send_away(self) -> None:
        while self._later:
            self._to_bedrock(*self._later.pop(0))
        if self._untagged:
            for player in self._plugin.server.online_players:
                if player.name in self._untagged:
                    self._mark(player)
        try:
            wanted = self._native.call("bedrock_leave")
        except Exception as e:  # noqa: BLE001
            if not self._quiet:
                self._quiet = True
                self._plugin.logger.warning(f"linked accounts: switching to Java does not work: {e}")
            return
        if not wanted:
            return
        on = {str(player.xuid or ""): player for player in self._plugin.server.online_players}
        for xuid in wanted:
            player = on.get(xuid)
            if player is None:
                self._native.call("bedrock_seen", {"xuid": xuid, "online": False})
            elif not self.is_java(player):
                self._plugin.logger.info(f"linked accounts: {player.name} switches from Bedrock to Java")
                player.kick("§eYou joined on Java§r\n\nYour accounts are linked, so you switched over.")

    def is_java(self, player) -> bool:
        return player.name in self._java

    def _mark(self, player) -> None:
        tags = player.scoreboard_tags
        java, has = self.is_java(player), TAG in tags
        if java and not has:
            # A player who was never here has no tag record. Adding a tag then makes one without a set, throws, and the
            # server aborts as soon as it reads the tags itself. So they wait until the server gave them a first tag.
            if tags:
                player.add_scoreboard_tag(TAG)
                self._untagged.discard(player.name)
            else:
                self._untagged.add(player.name)
        elif has and not java:
            player.remove_scoreboard_tag(TAG)

    def _report(self, player, online: bool) -> None:
        try:
            self._native.call("bedrock_seen", {"xuid": str(player.xuid or ""), "name": player.name,
                                               "id": str(player.unique_id), "online": online})
        except Exception as e:  # noqa: BLE001 - a link must never keep anyone from playing
            self._plugin.logger.warning(f"linked accounts: could not report {player.name}: {e}")

    def on_now(self, players) -> None:
        for player in players:
            if TAG in player.scoreboard_tags:
                self._java.add(player.name)
            else:
                self._report(player, True)

    @event_handler(priority=EventPriority.LOWEST)
    def on_login(self, event: PlayerLoginEvent) -> None:
        name = event.player.name
        (self._java.add if self._logins.pop(name, False) else self._java.discard)(name)
        self._mark(event.player)

    @event_handler(priority=EventPriority.LOWEST)
    def on_join(self, event: PlayerJoinEvent) -> None:
        self._mark(event.player)
        if not self.is_java(event.player):
            self._report(event.player, True)

    @event_handler
    def on_quit(self, event: PlayerQuitEvent) -> None:
        self._untagged.discard(event.player.name)
        if not self.is_java(event.player):
            self._report(event.player, False)
