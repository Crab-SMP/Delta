// delta-jsonui --check [dir]: the helper on a made-up screen. The painted list is painted again and
// compared with Perlin's render pixel for pixel, and the states a player changes are checked. With a
// directory, the pack, the requests and the replies stay in it.
#pragma once

#include "json.hpp"

#include <jsonui/image.hpp>
#include <jsonui/value.hpp>

#include <chrono>
#include <filesystem>
#include <fstream>
#include <functional>
#include <iostream>
#include <set>
#include <stdexcept>
#include <string>
#include <vector>

namespace check {

using jsonui::value;
namespace fs = std::filesystem;

#define CHECK(condition)                                                                                     \
    do {                                                                                                     \
        if (!(condition))                                                                                    \
            throw std::runtime_error("line " + std::to_string(__LINE__) + ": " #condition);                  \
    } while (false)

inline const char* const screen = R"JSON({"namespace":"made",
"screen":{"type":"screen","controls":[{"root":{"type":"panel","size":[640,360],"controls":[
  {"title":{"type":"label","text":"§lBold §r§oslant §r§k?? §r§cred","shadow":true,"size":[200,10],
    "anchor_from":"top_left","anchor_to":"top_left","offset":[10,8]}},
  {"lined":{"type":"label","text":"§nunder §mstruck","ignore_color_codes":true,"color":[0.2,1,0.4],
    "size":[120,10],"anchor_from":"top_left","anchor_to":"top_left","offset":[10,22]}},
  {"big":{"type":"label","text":"Large","font_size":"large","size":[80,20],
    "anchor_from":"top_left","anchor_to":"top_left","offset":[220,6]}},
  {"frame":{"type":"image","texture":"textures/ui/frame","nineslice_size":3,"size":[121,39],
    "anchor_from":"top_left","anchor_to":"top_left","offset":[10.3,36.7]}},
  {"tiles":{"type":"image","texture":"textures/ui/tile","tiled":true,"size":[33,17],
    "anchor_from":"top_left","anchor_to":"top_left","offset":[140,40]}},
  {"faded":{"type":"image","texture":"textures/ui/photo","size":[30.6,30],"keep_ratio":true,
    "color":[0.9,0.5,0.2,0.5],"grayscale":true,"anchor_from":"top_left","anchor_to":"top_left","offset":[180.4,40]}},
  {"smooth":{"type":"image","texture":"textures/ui/photo","size":[23,41],"bilinear":true,"keep_ratio":false,
    "uv":[3,2],"uv_size":[-20,18],"alpha":0.5,"anchor_from":"top_left","anchor_to":"top_left","offset":[220,36]}},
  {"gone":{"type":"image","texture":"textures/ui/not_there","size":[8,8]}},
  {"fade":{"type":"custom","renderer":"gradient_renderer","color1":[1,0,0,1],"color2":[0,0,1,0.5],
    "gradient_direction":"horizontal","size":[47,9],"anchor_from":"top_left","anchor_to":"top_left","offset":[10,82]}},
  {"bar":{"type":"custom","renderer":"progress_bar_renderer","size":[40,3],
    "property_bag":{"#progress_bar_visible":true,"#progress_bar_total_amount":10,"#progress_bar_current_amount":6},
    "anchor_from":"top_left","anchor_to":"top_left","offset":[70,85]}},
  {"item":{"type":"custom","renderer":"inventory_item_renderer","size":[16,16],
    "anchor_from":"top_left","anchor_to":"top_left","offset":[120,80]}},
  {"early_state":{"type":"panel","size":[0,0],"bindings":[
    {"binding_type":"view","source_control_name":"tab_a","source_property_name":"#toggle_state","target_property_name":"#a"},
    {"binding_type":"view","source_control_name":"tab_b","source_property_name":"#toggle_state","target_property_name":"#b"}]}},
  {"early_page":{"type":"panel","size":[100,12],"anchor_from":"top_left","anchor_to":"top_left","offset":[150,116],
    "bindings":[{"binding_type":"view","source_control_name":"early_state","source_property_name":"#b",
      "target_property_name":"#visible"}],
    "controls":[{"early_text":{"type":"label","text":"early page"}}]}},
  {"tab_a":{"type":"toggle","size":[30,12],"toggle_name":"tab","radio_toggle_group":true,
    "toggle_group_forced_index":0,"toggle_group_default_selected":0,
    "checked_control":"on","unchecked_control":"off","anchor_from":"top_left","anchor_to":"top_left","offset":[10,100],
    "controls":[{"on":{"type":"image","texture":"textures/ui/frame"}},{"off":{"type":"image","texture":"textures/ui/tile"}}]}},
  {"tab_b":{"type":"toggle","size":[30,12],"toggle_name":"tab","radio_toggle_group":true,
    "toggle_group_forced_index":1,"toggle_group_default_selected":0,
    "checked_control":"on","unchecked_control":"off","anchor_from":"top_left","anchor_to":"top_left","offset":[44,100],
    "controls":[{"on":{"type":"image","texture":"textures/ui/frame"}},{"off":{"type":"image","texture":"textures/ui/tile"}}]}},
  {"flip":{"type":"toggle","size":[30,12],"toggle_name":"flip",
    "checked_control":"on","unchecked_control":"off","anchor_from":"top_left","anchor_to":"top_left","offset":[78,100],
    "controls":[{"on":{"type":"image","texture":"textures/ui/frame"}},{"off":{"type":"image","texture":"textures/ui/tile"}}]}},
  {"second_page":{"type":"panel","size":[100,12],"anchor_from":"top_left","anchor_to":"top_left","offset":[10,116],
    "bindings":[{"binding_type":"view","source_control_name":"tab_b","source_property_name":"#toggle_state",
      "target_property_name":"#visible"}],
    "controls":[{"second_text":{"type":"label","text":"second page"}}]}},
  {"detail":{"type":"panel","size":[100,12],"anchor_from":"top_left","anchor_to":"top_left","offset":[10,130],
    "bindings":[{"binding_type":"view","source_control_name":"flip","source_property_name":"#toggle_state",
      "target_property_name":"#visible"}],
    "controls":[{"detail_text":{"type":"label","text":"details"}}]}},
  {"list":{"type":"scroll_view","size":[100,60],"anchor_from":"top_left","anchor_to":"top_left","offset":[10,150],
    "scroll_view_port":"vp","scroll_content":"rows","scrollbar_track":"rail","scrollbar_box":"thumb","controls":[
    {"vp":{"type":"panel","size":[80,60],"clips_children":true,"anchor_from":"top_left","anchor_to":"top_left","controls":[
      {"rows":{"type":"panel","size":[80,150],"anchor_from":"top_left","anchor_to":"top_left","controls":[
        {"row_0":{"type":"image","texture":"textures/ui/photo","size":[60,20],"keep_ratio":false,
          "anchor_from":"top_left","anchor_to":"top_left","offset":[0,0]}},
        {"row_1":{"type":"image","texture":"textures/ui/frame","nineslice_size":3,"size":[60,20],
          "anchor_from":"top_left","anchor_to":"top_left","offset":[0,25]}},
        {"row_2":{"type":"image","texture":"textures/ui/photo","size":[60,24],"keep_ratio":false,
          "anchor_from":"top_left","anchor_to":"top_left","offset":[0,48]}},
        {"row_text":{"type":"label","text":"cut by the list","anchor_from":"top_left","anchor_to":"top_left",
          "offset":[2,56]}},
        {"row_3":{"type":"image","texture":"textures/ui/tile","size":[60,20],"keep_ratio":false,
          "anchor_from":"top_left","anchor_to":"top_left","offset":[0,110]}}
      ]}}
    ]}},
    {"rail":{"type":"scroll_track","size":[8,60],"anchor_from":"top_left","anchor_to":"top_left","offset":[90,0]}},
    {"thumb":{"type":"scrollbar_box","draggable":"vertical","size":[8,60],"anchor_from":"top_left",
      "anchor_to":"top_left","offset":[90,0]}}
  ]}}
]}}]}})JSON";

// Every texel different, some of them transparent, so a wrong source rect shows.
inline void texture(const fs::path& file, int width, int height) {
    jsonui::image picture{width, height, std::vector<std::uint8_t>(std::size_t(width) * std::size_t(height) * 4)};
    for (int y = 0; y < height; ++y)
        for (int x = 0; x < width; ++x) {
            auto* p = picture.rgba.data() + (std::size_t(y) * width + x) * 4;
            p[0] = static_cast<std::uint8_t>(x * 255 / width);
            p[1] = static_cast<std::uint8_t>(y * 255 / height);
            p[2] = static_cast<std::uint8_t>((x + y) * 37);
            p[3] = (x + y) % 5 == 0 ? 120 : (x * y) % 11 == 3 ? 0 : 255;
        }
    CHECK(jsonui::save_png(file, picture));
}

inline double number(const value& v) {
    return v.NumberOr(-1);
}

inline const value& field(const value& o, const char* key) {
    const auto* v = o.Find(key);
    if (!v)
        throw std::runtime_error(std::string("reply without ") + key);
    return *v;
}

struct session {
    std::function<std::string(const std::string&)> handle;
    fs::path dir;
    int count = 0;

    value ask(const std::string& request) {
        const auto reply = handle(request);
        ++count;
        const auto name = std::to_string(count);
        std::ofstream(dir / ("request-" + name + ".json"), std::ios::binary) << request << '\n';
        std::ofstream(dir / ("reply-" + name + ".json"), std::ios::binary) << reply << '\n';
        value out;
        std::string error;
        if (!value::Parse(reply, out, error))
            throw std::runtime_error("reply is no JSON: " + error);
        const auto* ok = out.Find("ok");
        if (!ok || !ok->BoolOr(false))
            throw std::runtime_error("request failed: " + reply.substr(0, 300));
        return out;
    }

    value layout(const std::string& extra) {
        return ask(R"({"op":"layout","ref":"made.screen","w":640,"h":360)" + extra + "}");
    }
};

// The index of a control by id, or by its parent's id and its own; -1 without.
inline int control(const value& reply, const std::string& id, const std::string& parent = {}) {
    const auto& all = field(reply, "controls").ArrayOrEmpty();
    for (std::size_t i = 0; i < all.size(); ++i) {
        if (field(all[i], "id").StringOrEmpty() != id)
            continue;
        const auto p = static_cast<int>(number(field(all[i], "p")));
        if (parent.empty() || (p >= 0 && field(all[p], "id").StringOrEmpty() == parent))
            return static_cast<int>(i);
    }
    return -1;
}

inline double top(const value& reply, const std::string& id) {
    const int i = control(reply, id);
    CHECK(i >= 0);
    return number(field(field(reply, "controls").ArrayOrEmpty()[i], "rect").ArrayOrEmpty()[1]);
}

inline std::vector<value> ops(const value& reply, const std::string& kind, int of = -1) {
    std::vector<value> out;
    for (const auto& op : field(field(reply, "paint"), "ops").ArrayOrEmpty())
        if (field(op, "o").StringOrEmpty() == kind && (of < 0 || number(field(op, "c")) == of))
            out.push_back(op);
    return out;
}

// The paint of a reply against Perlin's own render of it.
inline void same_pixels(const value& reply) {
    const auto& c = field(reply, "check");
    CHECK(number(field(c, "differ")) == 0);
    CHECK(number(field(c, "skipped")) == 0);
    CHECK(number(field(c, "unlisted")) == 0);
}

inline void paint(session& s) {
    for (const char* gs : {"0.75", "1", "1.5", "2"}) {
        const auto r = s.layout(std::string(R"(,"paint":{"gs":)") + gs + R"(},"check":true)");
        same_pixels(r);
        CHECK(ops(r, "q", control(r, "frame")).size() == 9);
        CHECK(ops(r, "q", control(r, "tiles")).size() > 2);
        CHECK(ops(r, "x", control(r, "item")).size() == 1);
        CHECK(ops(r, "g", control(r, "fade")).size() == 1);
        CHECK(ops(r, "f", control(r, "bar")).size() == 2);
        CHECK(ops(r, "f", control(r, "lined")).size() > 4);
        CHECK(field(field(r, "paint"), "notex").ArrayOrEmpty().size() == 1);
    }
    const auto r = s.layout(R"(,"paint":{"gs":1},"check":true)");
    const auto text = ops(r, "t", control(r, "title"));
    CHECK(text.size() == 1 && field(text[0], "face").StringOrEmpty() == "default");
    CHECK(number(field(text[0], "h")) == 8 && number(field(text[0], "sh")) > 0);
    std::string plain;
    std::set<int> flags;
    for (const auto& g : field(text[0], "g").ArrayOrEmpty()) {
        plain += static_cast<char>(number(g.ArrayOrEmpty()[0]));
        flags.insert(static_cast<int>(number(g.ArrayOrEmpty()[5])));
    }
    CHECK(plain == "Boldslant??red");
    CHECK(flags.contains(0) && flags.contains(1) && flags.contains(2) && flags.contains(16));

    // The list cuts its third row: that quad says what it was without.
    const auto row = ops(r, "q", control(r, "row_2"));
    CHECK(row.size() == 1 && row[0].Find("u") && !row[0].Find("clip"));
    CHECK(number(field(row[0], "u").ArrayOrEmpty()[3]) > number(field(row[0], "d").ArrayOrEmpty()[3]));
    CHECK(ops(r, "t", control(r, "row_text")).at(0).Find("clip"));
    CHECK(ops(r, "q", control(r, "row_3")).empty());
    const auto all = s.layout(R"(,"paint":{"gs":1,"all":true})");
    CHECK(ops(all, "q", control(all, "row_3")).size() == 1);
    CHECK(ops(all, "q", control(all, "row_2")).size() == 1);
    CHECK(!ops(all, "q", control(all, "row_2"))[0].Find("u"));
    CHECK(!ops(all, "t", control(all, "row_text")).at(0).Find("clip"));
}

inline void state(session& s) {
    const auto before = s.layout("");
    CHECK(control(before, "on", "tab_a") >= 0 && control(before, "off", "tab_b") >= 0);
    CHECK(control(before, "second_text") < 0 && control(before, "detail_text") < 0);
    const auto after = s.layout(R"(,"toggles":{"tab#0":false,"tab#1":true,"flip#0":true})");
    CHECK(control(after, "off", "tab_a") >= 0 && control(after, "on", "tab_b") >= 0);
    CHECK(control(after, "on", "flip") >= 0);
    // Bindings that read a toggle by source_control_name follow it.
    CHECK(control(after, "second_text") >= 0 && control(after, "detail_text") >= 0);
    // So does a page written before the toggles it reads.
    CHECK(control(before, "early_text") < 0 && control(after, "early_text") >= 0);
    // The screen is kept: without the states it is as before.
    const auto back = s.layout("");
    CHECK(control(back, "on", "tab_a") >= 0 && control(back, "off", "flip") >= 0);
    CHECK(control(back, "early_text") < 0);
    CHECK(control(back, "second_text") < 0 && control(back, "detail_text") < 0);

    // A radio group alone, chosen and then left again on the kept screen.
    const auto second = s.layout(R"(,"toggles":{"tab#1":true})");
    CHECK(control(second, "on", "tab_b") >= 0 && control(second, "second_text") >= 0);
    const auto none = s.layout(R"(,"toggles":{"tab#0":false})");
    CHECK(control(none, "off", "tab_a") >= 0 && control(none, "off", "tab_b") >= 0);
    const auto first = s.layout("");
    CHECK(control(first, "on", "tab_a") >= 0 && control(first, "second_text") < 0);

    const int list = control(before, "list");
    CHECK(list >= 0);
    std::string path;
    esc(path, field(field(before, "controls").ArrayOrEmpty()[list], "path").StringOrEmpty());
    const auto scrolled = s.layout(",\"scroll\":{" + path + ":40}");
    CHECK(top(scrolled, "row_0") == top(before, "row_0") - 40);
    const auto top_again = s.layout("");
    CHECK(top(top_again, "row_0") == top(before, "row_0"));
}

inline int run(std::function<std::string(const std::string&)> handle, fs::path dir) {
    const bool keep = !dir.empty();
    if (!keep)
        dir = fs::temp_directory_path() /
              ("delta-jsonui-check-" +
               std::to_string(std::chrono::steady_clock::now().time_since_epoch().count()));
    int result = 0;
    try {
        fs::create_directories(dir / "pack" / "ui");
        fs::create_directories(dir / "pack" / "textures" / "ui");
        std::ofstream(dir / "pack" / "ui" / "_ui_defs.json", std::ios::binary) << R"({"ui_defs":["ui/made.json"]})";
        std::ofstream(dir / "pack" / "ui" / "made.json", std::ios::binary) << check::screen;
        texture(dir / "pack" / "textures" / "ui" / "frame.png", 12, 12);
        texture(dir / "pack" / "textures" / "ui" / "tile.png", 7, 5);
        texture(dir / "pack" / "textures" / "ui" / "photo.png", 40, 24);

        session s{std::move(handle), dir};
        std::string pack;
        esc(pack, (dir / "pack").generic_string());
        const auto loaded = s.ask(R"({"op":"load","prebuild":false,"packs":[)" + pack + "]}");
        CHECK(number(field(loaded, "proto")) == 2);
        CHECK(field(loaded, "features").ArrayOrEmpty().size() == 2);
        paint(s);
        state(s);
        std::cout << "ok: " << s.count << " requests\n";
    } catch (const std::exception& e) {
        std::cout << "failed: " << e.what() << '\n';
        result = 1;
    }
    std::error_code ignored;
    if (!keep)
        fs::remove_all(dir, ignored);
    return result;
}

#undef CHECK

}

inline int selftest(std::function<std::string(const std::string&)> handle, const std::filesystem::path& dir) {
    return check::run(std::move(handle), dir);
}
