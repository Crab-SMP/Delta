"""Which edition a player is on. A linked Java player (core: crab_links.go) has the name and the XUID of their Bedrock
player, so nothing in the name tells: the login does (auth/hook.py keeps the names of the Java logins). Java players carry
the tag TAG while they are on, for Crab Engine. The tag is part of the save both editions share, so every login sets it
anew. The core is told which Bedrock players are on."""
from endstone.event import EventPriority, PlayerJoinEvent, PlayerLoginEvent, PlayerQuitEvent, event_handler

TAG = "edition:java"


class Editions:
    def __init__(self, plugin, native, java_names: set):
        self._plugin = plugin
        self._native = native
        self._java = java_names

    def is_java(self, player) -> bool:
        return player.name in self._java

    def _mark(self, player) -> None:
        java, has = self.is_java(player), TAG in player.scoreboard_tags
        if java and not has:
            player.add_scoreboard_tag(TAG)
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
        self._mark(event.player)

    @event_handler(priority=EventPriority.LOWEST)
    def on_join(self, event: PlayerJoinEvent) -> None:
        self._mark(event.player)
        if not self.is_java(event.player):
            self._report(event.player, True)

    @event_handler
    def on_quit(self, event: PlayerQuitEvent) -> None:
        if TAG not in event.player.scoreboard_tags:
            self._report(event.player, False)
