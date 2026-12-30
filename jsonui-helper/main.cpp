// delta-jsonui: lays out Bedrock JSON UI screens for Delta with Perlin's jsonui
// (https://github.com/theperlinproject/jsonui, MIT). Delta runs it as a subprocess and talks
// newline-delimited JSON over stdin/stdout, one response line per request line:
//
//   {"op":"load","packs":[dirs, highest priority first],"assets":[extra texture/font dirs]}
//   {"op":"layout","ref":"server_form.third_party_server_screen","w":640,"h":360,"scale":1,
//    "globals":{"#title_text":...},"factories":{"name":[{"id":..,"collection":..,"index":..,"properties":{..}}]},
//    "collections":{"name":[{"#binding":value,...}]}}
//
// The HUD (Delta's HUD overlay) is a layout of "hud.hud_screen": factory items may carry "vars"
// (factory variables such as $actionbar_text), "time":0 keeps animations at their first frame, and
// "show_all":true lays every control out shown (where a pack's controls are, whatever their
// bindings say now), "defer_hidden":false evaluates hidden subtrees too, "fresh":true starts the
// screen anew (its animations from the start); else a screen is kept per reference and mode.
//
// What the player changed on the screen goes into the layout (the load reply's feature "state"):
// "toggles":{"<toggle_name>#<forced index>":true|false} and "scroll":{"<scroll_view path>":offset},
// the offset in GUI units. "paint":{"gs":1,"all":false} asks for what Perlin's rasterizer would
// paint at that GUI scale (feature "paint", see paint.hpp); "check":true with it has the helper
// paint that list again and compare it with a render (the self-test: delta-jsonui --check [dir]).
//
// A layout answers with the laid-out control tree in paint order: per control its parent index,
// id, instance path, type, collection and index, layer, rect and clip (GUI units), alpha, enabled,
// text and wrapped lines, resolved properties (texture, uv, uv_size, colour, ...) and property bag,
// and the draw order (indices of the images, labels and custom renderers drawn).
#include <jsonui/jsonui.hpp>
#include <jsonui/assets.hpp>
#include <jsonui/sprite.hpp>

#include "json.hpp"
#include "paint.hpp"
#include "selftest.hpp"

#include <chrono>
#include <cmath>
#include <cstdio>
#include <fstream>
#include <iostream>
#include <algorithm>
#include <map>
#include <memory>
#include <unordered_map>
#include <string>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

namespace {
using jsonui::value;

std::string error(const std::string& e) {
    std::string o = "{\"ok\":false,\"error\":";
    esc(o, e);
    return o + "}";
}
const value* get(const value& o, const char* k) {
    return o.Find(k);
}
std::vector<std::filesystem::path> paths(const value* a) {
    std::vector<std::filesystem::path> out;
    if (a)
        for (const auto& p : a->ArrayOrEmpty())
            out.push_back(std::filesystem::u8path(p.StringOrEmpty()));
    return out;
}

// The words a pack's ui files compare a form's title with: the quoted strings of expressions
// that read #title_text ("(#title_text - 'cbm:pc')", "('§j§l:' + ...)").
std::vector<std::string> titleWords(const std::vector<std::filesystem::path>& packs) {
    std::vector<std::string> out;
    for (const auto& root : packs) {
        std::error_code ec;
        for (auto it = std::filesystem::recursive_directory_iterator(root / "ui", ec);
             !ec && it != std::filesystem::recursive_directory_iterator(); it.increment(ec)) {
            if (!it->is_regular_file(ec) || it->path().extension() != ".json")
                continue;
            std::ifstream f(it->path(), std::ios::binary);
            std::string text((std::istreambuf_iterator<char>(f)), std::istreambuf_iterator<char>());
            for (std::size_t at = text.find("#title_text"); at != std::string::npos; at = text.find("#title_text", at + 1)) {
                const auto lineStart = text.rfind('"', at), lineEnd = text.find('"', at);
                if (lineStart == std::string::npos || lineEnd == std::string::npos)
                    continue;
                const auto expr = text.substr(lineStart + 1, lineEnd - lineStart - 1);
                for (std::size_t q = expr.find('\''); q != std::string::npos; q = expr.find('\'', q + 1)) {
                    const auto e = expr.find('\'', q + 1);
                    if (e == std::string::npos)
                        break;
                    auto word = expr.substr(q + 1, e - q - 1);
                    q = e;
                    if (word.size() >= 2 && word.size() <= 64 && std::ranges::find(out, word) == out.end())
                        out.push_back(word);
                }
            }
            if (out.size() > 400)
                return out;
        }
    }
    return out;
}

// A screen kept across requests, with what was set on it.
struct kept {
    std::unique_ptr<jsonui::screen> screen;
    std::vector<std::string> globals, collections;
    std::unordered_map<std::string, int> radio;     // selected index by toggle group
    std::unordered_map<std::string, float> scroll;  // offset by scroll view path
    std::map<std::string, bool> toggles;            // the states set as control properties
    jsonui::services::LaterViews later;             // what view bindings read of controls built after them
    bool show_all = false, defer_hidden = true;

    // The host services of the screen; they read radio and scroll at every layout.
    jsonui::services services() {
        jsonui::services svc;
        if (show_all) {
            // Every control laid out shown (its #visible overridden after its bindings ran).
            static const jsonui::bindings shown{{"#visible", value(true)}};
            svc.controlOverrides = [](std::string_view) { return &shown; };
        } else {
            // A pack's form screens hang in one tree, chosen by the title: the hidden ones
            // are not evaluated until a form shows them ("defer_hidden":false: all are).
            svc.deferHiddenSubtrees = defer_hidden;
        }
        svc.radioSelection = &radio;
        svc.scrollOffsets = &scroll;
        svc.laterViews = &later;
        return svc;
    }
};

std::string text_of(const value& props, const char* key) {
    const auto* v = props.Find(key);
    return v && v->IsString() ? v->StringOrEmpty() : std::string();
}

// A view binding finds only controls built before its own, but the game reads later ones too (a tab
// page's selection, written above its toggles): what those hold is kept and the screen laid out
// again until it stays the same.
const jsonui::frame& layout_settled(kept& k, jsonui::extent view) {
    for (int pass = 0; pass < 4; ++pass) {
        const auto& frame = k.screen->layout(view);
        std::unordered_map<std::string, jsonui::bindings> bags;
        if (!k.later.wanted.empty())
            for (const auto& c : frame.controls) {
                if (!k.later.wanted.contains(c.id) || bags.contains(c.id))
                    continue;
                auto& bag = bags[c.id];
                for (const auto& [name, v] : c.property_bag.ObjectOrEmpty())
                    bag.insert_or_assign(name, v);
            }
        if (bags == k.later.bags)
            return frame;
        k.later.bags = std::move(bags);
        k.screen->set_services(k.services());
    }
    return k.screen->layout(view);
}

// The player's toggle states and the open dropdown's choice, set on the laid-out screen. A toggle
// of a radio group is chosen through its group, any other has its #toggle_state set. Laid out again
// while something changed: a state can bring up controls with toggles of their own.
void set_toggles(kept& k, const value* choice, const std::map<std::string, bool>& states, jsonui::extent view,
                 double settle) {
    for (int pass = 0; pass < 4; ++pass) {
        const auto& frame = layout_settled(k, view);
        std::unordered_map<std::string, int> radio; // only what this request chooses
        std::vector<std::string> picked;
        std::vector<std::pair<std::string, int>> cleared;
        bool changed = false;
        for (const auto& c : frame.controls) {
            if (c.type != "toggle" && c.type != "dropdown")
                continue;
            const auto name = text_of(c.properties, "toggle_name");
            if (name.empty())
                continue;
            if (choice && c.type == "toggle")
                if (auto* want = choice->Find(c.collection))
                    radio[name] = static_cast<int>(want->NumberOr(0));
            const auto* forced = c.properties.Find("toggle_group_forced_index");
            const auto found = states.find(
                name + "#" + std::to_string(forced && forced->IsNumber() ? static_cast<int>(forced->NumberOr(0)) : 0));
            if (found == states.end())
                continue;
            const auto* now = c.property_bag.Find("#toggle_state");
            const bool on = now && now->IsBool() && now->BoolOr(false);
            const auto* group = c.properties.Find("radio_toggle_group");
            const auto* index = c.property_bag.Find("#toggle_index");
            if (group && group->BoolOr(false) && index) {
                const int at = static_cast<int>(index->NumberOr(0));
                if (found->second) {
                    radio[name] = at;
                    picked.push_back(name);
                } else if (const auto was = k.radio.find(name); on || (was != k.radio.end() && was->second == -1))
                    cleared.emplace_back(name, at);
            } else if (on != found->second) {
                k.screen->set_control_property(c.path, "#toggle_state", value(found->second));
                k.toggles = states;
                changed = true;
            }
        }
        // A group whose selected toggle was switched off, with no other switched on: none.
        for (const auto& [name, at] : cleared)
            if (std::ranges::find(picked, name) == picked.end())
                radio[name] = -1;
        if (radio != k.radio) {
            k.radio = std::move(radio);
            k.screen->set_services(k.services());
            changed = true;
        }
        if (!changed)
            return;
        k.screen->layout(view);
        if (settle > 0 && k.screen->animating())
            k.screen->update(settle);
    }
}

struct helper {
    std::unique_ptr<jsonui::context> ctx;
    std::unordered_map<std::string, kept> screens;

    std::string load(const value& req) {
        auto packs = paths(get(req, "packs"));
        auto assets = paths(get(req, "assets"));
        screens.clear();
        ctx = std::make_unique<jsonui::context>();
        ctx->set_platform(jsonui::platform::windows_desktop);
        ctx->set_locale(get(req, "locale") ? get(req, "locale")->StringOrEmpty() : "en_US");
        const bool ok = ctx->load_packs(packs);
        auto roots = assets;
        roots.insert(roots.end(), packs.begin(), packs.end());
        ctx->set_asset_roots(roots);
        // Prebuild: the form screen evaluated once with every hidden screen of the packs too
        // (and a form of each factory kind), so their definitions are compiled now and a form
        // later only binds its data.
        double prebuildMs = 0;
        std::size_t prebuilt = 0;
        if (ok && (!get(req, "prebuild") || get(req, "prebuild")->BoolOr(true))) {
            const auto t = std::chrono::steady_clock::now();
            try {
                const std::string ref = "server_form.third_party_server_screen";
                auto& k = screens[ref];
                auto& slot = k.screen;
                slot = std::make_unique<jsonui::screen>(ctx->create(ref));
                for (const char* kind : {"custom_form", "long_form"}) {
                    jsonui::factory_item fi;
                    fi.id = kind;
                    slot->set_factory("server_form_factory", {fi});
                    slot->layout({640, 360});
                }
                slot->set_services(k.services());
                slot->fire("screen.entrance");
                slot->layout({640, 360});
                // Each screen a form title selects (the quoted words the packs' bindings test
                // #title_text against), laid out once with that title.
                jsonui::factory_item fi;
                fi.id = "long_form";
                slot->set_factory("server_form_factory", {fi});
                for (const auto& title : titleWords(packs)) {
                    slot->set("#title_text", jsonui::value(title));
                    slot->layout({640, 360});
                    slot->update(30);
                    slot->layout({640, 360});
                }
                slot->unset("#title_text");
                prebuilt = titleWords(packs).size();
            } catch (const std::exception&) {
                screens.clear();
            }
            prebuildMs = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - t).count();
        }
        std::string o = ok ? "{\"ok\":true" : "{\"ok\":false,\"error\":\"load_packs failed\"";
        o += ",\"proto\":2,\"features\":[\"state\",\"paint\"]";
        o += ",\"prebuilt\":" + std::to_string(prebuilt) + ",\"prebuild_ms\":";
        num(o, prebuildMs);
        o += ",\"fonts\":";
        esc(o, ctx->fonts() ? ctx->fonts()->description() : "");
        // Where the engine puts a label's letters below its box's top: half of what a one-line
        // label is higher than its letters.
        float rise = 0;
        if (ctx->fonts()) {
            const auto one = ctx->fonts()->layout_metrics("a", jsonui::text_style{});
            rise = (one.height - one.first_line) / 2;
        }
        o += ",\"rise\":";
        num(o, rise);
        o += ",\"diagnostics\":[";
        int n = 0;
        for (const auto& d : ctx->diagnostics()) {
            if (n >= 50)
                break;
            o += n++ ? "," : "";
            esc(o, d);
        }
        return o + "]}";
    }

    std::string layout(const value& req) {
        if (!ctx)
            return error("no packs loaded");
        const auto t0 = std::chrono::steady_clock::now();
        const std::string ref = get(req, "ref") ? get(req, "ref")->StringOrEmpty() : "server_form.third_party_server_screen";
        const float w = static_cast<float>(get(req, "w") ? get(req, "w")->NumberOr(640) : 640);
        const float h = static_cast<float>(get(req, "h") ? get(req, "h")->NumberOr(360) : 360);
        const float scale = static_cast<float>(get(req, "scale") ? get(req, "scale")->NumberOr(1) : 1);
        // One screen per reference is kept across requests: a new form only rebinds its data
        // (globals, factories, collections) and the engine reuses what did not change.
        const bool showAll = get(req, "show_all") && get(req, "show_all")->BoolOr(false);
        const bool deferHidden = !get(req, "defer_hidden") || get(req, "defer_hidden")->BoolOr(true);
        const std::string key = showAll ? ref + "\x01all" : deferHidden ? ref : ref + "\x01eval";
        auto& k = screens[key];
        std::map<std::string, bool> toggles;
        if (auto* t = get(req, "toggles"))
            for (const auto& [name, v] : t->ObjectOrEmpty())
                toggles.insert_or_assign(name, v.BoolOr(false));
        std::unordered_map<std::string, float> scroll;
        if (auto* t = get(req, "scroll"))
            for (const auto& [path, v] : t->ObjectOrEmpty())
                scroll.insert_or_assign(path, static_cast<float>(v.NumberOr(0)));
        // "fresh": a new screen, its animations started again from this request (a HUD frame).
        // A state set on a control cannot be taken back, so other states need a new screen too.
        if ((get(req, "fresh") && get(req, "fresh")->BoolOr(false)) || (!k.toggles.empty() && k.toggles != toggles))
            k = kept{};
        const bool fresh = !k.screen;
        if (fresh) {
            k.show_all = showAll;
            k.defer_hidden = deferHidden;
            k.scroll = std::move(scroll);
            k.screen = std::make_unique<jsonui::screen>(ctx->create(ref));
            k.screen->set_gui_scale(scale);
            k.screen->set_services(k.services());
        } else if (k.scroll != scroll) {
            k.scroll = std::move(scroll);
            k.screen->set_services(k.services());
        }
        auto& screen = *k.screen;
        auto& last = k.globals;
        std::vector<std::string> now;
        if (auto* g = get(req, "globals"))
            for (const auto& [k, v] : g->ObjectOrEmpty()) {
                now.push_back(k);
                if (k.starts_with('$'))
                    screen.set_variable(k, v);
                else
                    screen.set(k, v);
            }
        for (const auto& k : last)
            if (std::find(now.begin(), now.end(), k) == now.end())
                k.starts_with('$') ? (void)screen.unset_variable(k) : (void)screen.unset(k);
        last = now;
        auto& lastColl = k.collections;
        std::vector<std::string> nowColl;
        if (auto* c = get(req, "collections"))
            for (const auto& [name, rows] : c->ObjectOrEmpty()) {
                nowColl.push_back(name);
                std::vector<jsonui::bindings> out;
                for (const auto& r : rows.ArrayOrEmpty()) {
                    jsonui::bindings b;
                    for (const auto& [k, v] : r.ObjectOrEmpty())
                        b.insert_or_assign(k, v);
                    out.push_back(std::move(b));
                }
                screen.set_collection(name, std::move(out));
            }
        for (const auto& k : lastColl)
            if (std::find(nowColl.begin(), nowColl.end(), k) == nowColl.end())
                screen.set_collection(k, {});
        lastColl = nowColl;
        if (auto* f = get(req, "factories"))
            for (const auto& [name, items] : f->ObjectOrEmpty()) {
                std::vector<jsonui::factory_item> out;
                for (const auto& it : items.ArrayOrEmpty()) {
                    jsonui::factory_item fi;
                    fi.id = get(it, "id") ? get(it, "id")->StringOrEmpty() : "";
                    if (auto* c = get(it, "collection"))
                        fi.collection = c->StringOrEmpty();
                    if (auto* i = get(it, "index"))
                        fi.index = static_cast<int>(i->NumberOr(-1));
                    if (auto* p = get(it, "properties"))
                        for (const auto& [k, v] : p->ObjectOrEmpty())
                            fi.properties.insert_or_assign(k, v);
                    if (auto* p = get(it, "vars"))
                        for (const auto& [k, v] : p->ObjectOrEmpty())
                            fi.vars.insert_or_assign(k, v);
                    out.push_back(std::move(fi));
                }
                screen.set_factory(name, std::move(out));
            }
        const auto tBind = std::chrono::steady_clock::now();
        if (fresh)
            screen.fire("screen.entrance");
        // Animations run to their end: the settled screen (one long step after the layout that
        // starts them, then the layout that shows where they ended).
        const double settle = get(req, "time") ? get(req, "time")->NumberOr(30) : 30;
        screen.layout({w, h});
        const auto tLayout = std::chrono::steady_clock::now();
        if (settle > 0 && screen.animating()) {
            screen.update(settle);
            screen.layout({w, h});
        }
        const auto* radio = get(req, "radio");
        if (radio && radio->ObjectOrEmpty().empty())
            radio = nullptr;
        if (!showAll) {
            if (radio || !toggles.empty())
                set_toggles(k, radio, toggles, {w, h}, settle);
            else if (!k.radio.empty()) {
                k.radio.clear();
                screen.set_services(k.services());
                screen.layout({w, h});
                if (settle > 0 && screen.animating())
                    screen.update(settle);
            }
        }
        const auto& fr = layout_settled(k, {w, h});
        const auto ms = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - t0).count();
        std::string o;
        o.reserve(fr.controls.size() * 400);
        o += "{\"ok\":true,\"ms\":";
        num(o, ms);
        const auto d = [](auto a, auto b) { return std::chrono::duration<double, std::milli>(b - a).count(); };
        o += ",\"bind_ms\":";
        num(o, d(t0, tBind));
        o += ",\"layout_ms\":";
        num(o, d(tBind, tLayout));
        o += ",\"compiled\":" + std::to_string(screen.compilation_count()) + ",\"evals\":" + std::to_string(screen.evaluation_count());
        o += ",\"reused\":" + std::to_string(screen.last_evaluation().reused) + ",\"rebuilt\":" + std::to_string(screen.last_evaluation().rebuilt);
        // Controls inside a scroll view: the host scrolls and cuts those itself.
        std::vector<char> scrolled(fr.controls.size());
        const auto pics = ctx->resources();
        o += ",\"controls\":[";
        for (std::size_t i = 0; i < fr.controls.size(); ++i) {
            const auto& c = fr.controls[i];
            if (c.parent_index != jsonui::no_control && std::size_t(c.parent_index) < i)
                scrolled[i] = scrolled[c.parent_index] || fr.controls[c.parent_index].type == "scroll_view";
            o += i ? ",{" : "{";
            o += "\"p\":";
            o += c.parent_index == jsonui::no_control ? "-1" : std::to_string(c.parent_index);
            o += ",\"id\":";
            esc(o, c.id);
            o += ",\"path\":";
            esc(o, c.path);
            o += ",\"type\":";
            esc(o, c.type);
            if (!c.collection.empty()) {
                o += ",\"coll\":";
                esc(o, c.collection);
            }
            o += ",\"index\":" + std::to_string(c.index) + ",\"layer\":" + std::to_string(c.layer) + ",\"rect\":[";
            num(o, c.bounds.x), o += ",", num(o, c.bounds.y), o += ",", num(o, c.bounds.width), o += ",", num(o, c.bounds.height);
            o += "],\"clip\":[";
            num(o, c.clip.x), o += ",", num(o, c.clip.y), o += ",", num(o, c.clip.width), o += ",", num(o, c.clip.height);
            o += "]";
            if (scrolled[i])
                o += ",\"scrolled\":true";
            // A picture as it is drawn: where (GUI units) and which part of the texture (texels),
            // [x, y, w, h, u, v, uw, vh, texture w, h]; [] when nothing of it shows. Not given for
            // one drawn in several parts (nine-slice, tiled).
            if (const auto* t = c.type == "image" ? c.properties.Find("texture") : nullptr; t && t->IsString() && pics) {
                if (const auto tex = pics->texture(t->StringOrEmpty(), jsonui::texture_file_system(c.properties))) {
                    auto node = c;
                    if (scrolled[i])
                        node.clip = {-1e6f, -1e6f, 2e6f, 2e6f};
                    const auto quads = jsonui::sprite_geometry(node, *tex);
                    if (quads.size() < 2) {
                        o += ",\"quad\":[";
                        if (!quads.empty()) {
                            const auto& q = quads[0];
                            const float v[] = {q.destination.x, q.destination.y, q.destination.width, q.destination.height,
                                               q.source.x, q.source.y, q.source.width, q.source.height,
                                               float(tex->width), float(tex->height)};
                            for (int k = 0; k < 10; ++k) {
                                o += k ? "," : "";
                                num(o, v[k]);
                            }
                        }
                        o += "]";
                    }
                }
            }
            o += ",\"alpha\":";
            num(o, c.alpha);
            o += c.enabled ? ",\"enabled\":true" : ",\"enabled\":false";
            if (!c.text.empty()) {
                o += ",\"text\":";
                esc(o, c.text);
            }
            if (!c.lines.empty()) {
                o += ",\"lines\":[";
                for (std::size_t k = 0; k < c.lines.size(); ++k) {
                    o += k ? "," : "";
                    esc(o, c.lines[k]);
                }
                o += "]";
            }
            if (c.scroll_range > 0) {
                o += ",\"scroll\":[";
                num(o, c.scroll_offset), o += ",", num(o, c.scroll_range);
                o += "]";
            }
            if (c.properties.IsObject())
                o += ",\"props\":" + c.properties.Dump();
            if (c.property_bag.IsObject() && !c.property_bag.ObjectOrEmpty().empty())
                o += ",\"bag\":" + c.property_bag.Dump();
            o += "}";
        }
        o += "],\"draws\":[";
        for (std::size_t i = 0; i < fr.draws.size(); ++i) {
            o += i ? "," : "";
            o += std::to_string(fr.draws[i].control_index);
        }
        o += ']';
        if (const auto* want = get(req, "paint"); want && want->IsObject())
            paint_of(o, fr, *want, get(req, "check") && get(req, "check")->BoolOr(false));
        o += ",\"missing\":[";
        int n = 0;
        for (const auto& m : screen.report().missingControls) {
            if (n >= 50)
                break;
            o += n++ ? "," : "";
            esc(o, m);
        }
        return o + "]}";
    }

    // The reply's "paint" (and "check") for a frame.
    void paint_of(std::string& o, const jsonui::frame& frame, const value& want, bool check) {
        const auto* g = want.Find("gs");
        const float gs = static_cast<float>(g ? g->NumberOr(1) : 1);
        const auto* a = want.Find("all");
        const bool all = a && a->BoolOr(false);
        if (!std::isfinite(gs) || gs <= 0 || gs > 8 || !ctx->resources())
            return;
        jsonui::renderer renderer(ctx->resources(), ctx->fonts());
        jsonui::image scratch;
        jsonui::frame full;
        if (all)
            full = paint::whole(frame);
        const auto& shown = all ? full : frame;
        const auto recorded = paint::record(renderer, shown, gs, all, scratch);
        o += ",\"paint\":";
        paint::writer{o, shown, recorded, *ctx->resources(), gs, all}.write();
        if (check && !all) {
            o += ",\"check\":";
            paint::check(o, renderer, frame, recorded, scratch, *ctx->resources(), *ctx->fonts(), gs);
        }
    }
};

// A request line's reply line.
std::string handle(helper& h, const std::string& line, bool& quit) {
    try {
        value req;
        std::string err;
        if (!value::Parse(line, req, err))
            return error("bad request: " + err);
        const std::string op = get(req, "op") ? get(req, "op")->StringOrEmpty() : "";
        if (op == "load")
            return h.load(req);
        if (op == "layout")
            return h.layout(req);
        if (op == "quit") {
            quit = true;
            return {};
        }
        return error("unknown op " + op);
    } catch (const std::exception& e) {
        return error(e.what());
    }
}
}

int main(int argc, char** argv) {
#ifdef _WIN32
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);
#endif
    if (argc > 1 && std::string_view(argv[1]) == "--version") {
        std::cout << "delta-jsonui 1 (Perlin jsonui " PERLIN_JSONUI_COMMIT_STR ")\n";
        return 0;
    }
    if (argc == 4 && std::string_view(argv[1]) == "--extract-fonts") {
        // The game's fonts out of its vanilla pack (loose or in __brarchive/font.brarchive) into
        // OUT/font: the pack Delta gives the helper for Bedrock's own text metrics.
        jsonui::assets src({std::filesystem::u8path(argv[2])});
        const auto out = std::filesystem::u8path(argv[3]) / "font";
        std::filesystem::create_directories(out);
        std::vector<std::string> names{"default8.png", "default8.json", "default8_1.png", "default8_2.png", "ascii_sga.png",
                                       "ascii_sga.json", "emoticons.json", "font_metadata.json", "glyph_E0.png",
                                       "minecraft-ten.ttf", "Mojangles.ttf"};
        for (int i = 0; i < 256; ++i) {
            char b[16];
            std::snprintf(b, sizeof b, "glyph_%02X.png", i);
            names.emplace_back(b);
        }
        int n = 0;
        for (const auto& name : names)
            if (auto data = src.read("font/" + name)) {
                std::ofstream f(out / name, std::ios::binary);
                f.write(data->data(), static_cast<std::streamsize>(data->size()));
                ++n;
            }
        std::cout << n << " font files\n";
        return n ? 0 : 1;
    }
    helper h;
    bool quit = false;
    if (argc > 1 && std::string_view(argv[1]) == "--check")
        return selftest([&](const std::string& line) { return handle(h, line, quit); },
                        argc > 2 ? std::filesystem::u8path(argv[2]) : std::filesystem::path());
    std::ios::sync_with_stdio(false);
    for (std::string line; std::getline(std::cin, line);) {
        if (line.empty())
            continue;
        const auto out = handle(h, line, quit);
        if (quit)
            break;
        std::cout << out << '\n' << std::flush;
    }
    return 0;
}
