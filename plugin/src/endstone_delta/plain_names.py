"""Java players have a prefix in their name on the server ([core.options] name_prefix), so nobody else can have it.
Bedrock clients take the names of the player list in the pause menu and of command suggestions from two packets: there the
prefix is left out. Registered with the first Java player, so a server without any pays nothing for it."""
from endstone.event import PacketSendEvent, PlayerLoginEvent, event_handler

ADD_PLAYER = 12
PLAYER_LIST = 63


def _string(text: str) -> bytes:
    raw = text.encode("utf-8")
    size, out = len(raw), bytearray()
    while size >= 0x80:
        out.append((size & 0x7F) | 0x80)
        size >>= 7
    out.append(size)
    return bytes(out) + raw


class _Packets:
    def __init__(self, names):
        self._names = names

    @event_handler
    def on_names(self, event: PacketSendEvent) -> None:
        if event.packet_id != PLAYER_LIST and event.packet_id != ADD_PLAYER:
            return
        player = event.player
        if player is not None and (player.name in self._names.seen or player.name in self._names.java):
            return
        payload = event.payload
        plain = self._names.plain(payload)
        if plain is not payload:
            event.payload = plain


class PlainNames:
    def __init__(self, plugin, prefix: str, java: set):
        self._plugin = plugin
        self._prefix = prefix
        self._listening = False
        self.seen = {}
        self.java = java  # linked Java players have no prefix, and still need the real names

    def add(self, name: str) -> None:
        if not name.startswith(self._prefix) or name in self.seen:
            return
        self.seen[name] = (_string(name), _string(name[len(self._prefix):]))
        if not self._listening:
            self._listening = True
            self._plugin.register_events(_Packets(self))

    def plain(self, payload: bytes) -> bytes:
        for real, shown in self.seen.values():
            if real in payload:
                payload = payload.replace(real, shown)
        return payload

    @event_handler
    def on_login(self, event: PlayerLoginEvent) -> None:
        self.add(event.player.name)
