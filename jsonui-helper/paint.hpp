// The "paint" of a layout reply: what Perlin's rasterizer would paint of the laid-out frame,
// recorded from its own calls (hooks/paint_hooks.hpp) and written in the format Delta reads
// (bedrockpack/javapack/uidraw_paint.go). Coordinates are pixels of the canvas at GUI scale gs.
#pragma once

#include "Canvas.hpp"
#include "json.hpp"
#include "paint_hooks.hpp"

#include <jsonui/detail/LabelStyle.hpp>
#include <jsonui/jsonui.hpp>
#include <jsonui/render.hpp>
#include <jsonui/sprite.hpp>

#include <algorithm>
#include <cmath>
#include <map>
#include <string>
#include <utility>
#include <vector>

namespace paint {

using delta_paint::box;
using delta_paint::kind;
using delta_paint::op;

inline constexpr jsonui::rect everywhere{-1e6f, -1e6f, 2e6f, 2e6f};

// The canvas renderer::render makes for a viewport.
inline jsonui::image canvas_of(const jsonui::frame& frame, float gs) {
    jsonui::image out;
    out.width = std::clamp(static_cast<int>(std::lround(frame.viewport.width * gs)), 1, 16384);
    out.height = std::clamp(static_cast<int>(std::lround(frame.viewport.height * gs)), 1, 16384);
    out.rgba.assign(std::size_t(out.width) * std::size_t(out.height) * 4, 0);
    return out;
}

inline std::string renderer_name(const jsonui::control& c) {
    const auto* name = c.properties.Find("renderer");
    return name && name->IsString() ? name->StringOrEmpty() : std::string();
}

// The frame with nothing left out: every picture, label and custom renderer drawn, also those the
// engine leaves out of the draw list because their clip hides them, and no control cut by its clip.
// Without the renderers that blend pixels themselves: unclipped they would leave the canvas.
inline jsonui::frame whole(const jsonui::frame& frame) {
    auto out = frame;
    out.draws.clear();
    for (std::size_t i = 0; i < out.controls.size(); ++i) {
        auto& c = out.controls[i];
        c.clip = everywhere;
        if (c.type == "image" || c.type == "image_cycler")
            out.draws.push_back({jsonui::command_kind::image, i});
        else if (c.type == "label" || c.type == "label_cycler")
            out.draws.push_back({jsonui::command_kind::label, i});
        else if (const auto name = renderer_name(c);
                 c.type == "custom" && name != "vignette_renderer" && name != "progress_indicator_renderer" &&
                 name != "cursor_renderer" && name != "splash_text_renderer")
            out.draws.push_back({jsonui::command_kind::custom, i});
    }
    std::ranges::stable_sort(out.draws, {}, [&](const jsonui::draw_command& d) {
        return out.controls[d.control_index].layer;
    });
    return out;
}

// The paint calls of a frame. scratch gets what a renderer paints past the hooks. all: nothing is
// cut by the canvas edges either (the frame is whole()).
inline delta_paint::recording record(jsonui::renderer& renderer, const jsonui::frame& frame, float gs,
                                     bool all, jsonui::image& scratch) {
    scratch = canvas_of(frame, gs);
    delta_paint::recording out;
    out.all = all;
    jsonui::render_options options;
    options.gui_scale = gs;
    struct scope {
        explicit scope(delta_paint::recording& r) {
            delta_paint::active = &r;
        }
        ~scope() {
            delta_paint::active = nullptr;
        }
    } recording(out);
    renderer.render_into(scratch, frame, options);
    return out;
}

inline std::uint32_t pack(const delta_paint::colour& c, float opacity = 1) {
    return jsonui::pack_color(c.r, c.g, c.b, c.a * opacity);
}

// The paint of a recorded frame, written as the reply's "paint" object.
struct writer {
    std::string& o;
    const jsonui::frame& frame;
    const delta_paint::recording& rec;
    const jsonui::assets& resources;
    float gs;
    bool all;

    std::string ops{}, textures{}, missing{};
    std::map<std::pair<std::string, std::string>, int> indices{};
    std::vector<std::string> not_found{};

    jsonui::raster::canvas canvas(jsonui::image& none) const {
        return {none, gs, {0, 0, static_cast<int>(std::lround(frame.viewport.width * gs)),
                           static_cast<int>(std::lround(frame.viewport.height * gs))}};
    }

    static void rect_of(std::string& s, const box& b) {
        s += '[' + std::to_string(b.x0) + ',' + std::to_string(b.y0) + ',' + std::to_string(b.x1 - b.x0) +
             ',' + std::to_string(b.y1 - b.y0) + ']';
    }

    static void numbers(std::string& s, std::initializer_list<double> values) {
        char first = '[';
        for (const double v : values) {
            s += first;
            num(s, v);
            first = ',';
        }
        s += ']';
    }

    // Starts an op: its kind and control.
    void begin(char o_kind, std::size_t control) {
        ops += ops.empty() ? "{\"o\":\"" : ",{\"o\":\"";
        ops += o_kind;
        ops += "\",\"c\":" + std::to_string(control);
    }

    void clip(const box& cut, const box& dst) {
        if (all || cut.covers(dst))
            return;
        ops += ",\"clip\":[" + std::to_string(cut.x0) + ',' + std::to_string(cut.y0) + ',' +
               std::to_string(cut.x1) + ',' + std::to_string(cut.y1) + ']';
    }

    void colour(const char* key, std::uint32_t c) {
        if (c != 0xffffffffu)
            ops += std::string(",\"") + key + "\":" + std::to_string(c);
    }

    int texture(const delta_paint::source& s) {
        const auto [it, fresh] = indices.try_emplace({s.ref, s.file_system}, static_cast<int>(indices.size()));
        if (fresh) {
            textures += textures.empty() ? "[" : ",[";
            esc(textures, s.ref);
            textures += ',';
            esc(textures, s.file_system);
            textures += ',' + std::to_string(s.picture->width) + ',' + std::to_string(s.picture->height) + ']';
        }
        return it->second;
    }

    // A fill or a gradient.
    void solid(const op& p) {
        begin(p.what == kind::fill ? 'f' : 'g', p.control);
        ops += ",\"d\":";
        rect_of(ops, p.dst);
        colour("col", pack(p.color, p.opacity));
        if (p.what == kind::gradient) {
            colour("col2", pack(p.color2, p.opacity));
            ops += p.horizontal ? ",\"dir\":\"x\"" : ",\"dir\":\"y\"";
        }
        clip(p.clip, p.dst);
        ops += '}';
    }

    // A custom renderer whose paint the list does not have: the host's content, or none.
    void other(std::size_t index) {
        const auto& c = frame.controls[index];
        jsonui::image none;
        const auto cv = canvas(none);
        const auto area = cv.snap(c.bounds);
        const auto cut = all ? jsonui::raster::irect{-(1 << 24), -(1 << 24), 1 << 24, 1 << 24}
                             : cv.clip_of(c.clip);
        if (c.alpha <= 0 || c.bounds.width <= 0 || c.bounds.height <= 0 ||
            jsonui::raster::intersect(area, cut).empty())
            return;
        const box dst{area.x0, area.y0, area.x1, area.y1};
        begin('x', index);
        ops += ",\"r\":";
        esc(ops, renderer_name(c));
        ops += ",\"d\":";
        rect_of(ops, dst);
        clip({cut.x0, cut.y0, cut.x1, cut.y1}, dst);
        ops += '}';
    }

    // The quads of an image control. When the control's clip cut a quad's geometry, "u" is the
    // quad as it would be without.
    void quads(std::size_t index, std::size_t from, std::size_t to) {
        const auto& c = frame.controls[index];
        std::vector<jsonui::sprite_quad> cut, whole;
        std::vector<std::size_t> origin; // of each cut quad, in whole
        const float pixel = 1 / gs;
        const bool may_cut = !all && (c.bounds.x - pixel < c.clip.x || c.bounds.y - pixel < c.clip.y ||
                                      c.bounds.x + c.bounds.width + pixel > c.clip.x + c.clip.width ||
                                      c.bounds.y + c.bounds.height + pixel > c.clip.y + c.clip.height);
        std::size_t next = 0;
        jsonui::image none;
        const auto cv = canvas(none);
        for (auto i = from; i < to; ++i) {
            const auto& p = rec.ops[i];
            if (p.what != kind::picture || p.source < 0)
                continue;
            const auto& source = rec.sources[static_cast<std::size_t>(p.source)];
            if (may_cut && whole.empty()) {
                if (auto info = resources.texture(source.ref, source.file_system)) {
                    info->width = source.picture->width;
                    info->height = source.picture->height;
                    cut = jsonui::sprite_geometry(c, *info, gs);
                    auto node = c;
                    node.clip = everywhere;
                    whole = jsonui::sprite_geometry(node, *info, gs);
                    for (std::size_t k = 0; k < whole.size(); ++k) {
                        const auto& d = whole[k].destination;
                        if (std::min(d.x + d.width, c.clip.x + c.clip.width) > std::max(d.x, c.clip.x) &&
                            std::min(d.y + d.height, c.clip.y + c.clip.height) > std::max(d.y, c.clip.y))
                            origin.push_back(k);
                    }
                }
            }
            begin('q', index);
            ops += ",\"t\":" + std::to_string(texture(source));
            ops += ",\"d\":";
            rect_of(ops, p.dst);
            ops += ",\"s\":";
            numbers(ops, {p.src.x, p.src.y, p.src.width, p.src.height});
            colour("col", pack(p.color));
            if (const int f = (p.bilinear ? 1 : 0) | (p.grayscale ? 2 : 0))
                ops += ",\"f\":" + std::to_string(f);
            clip(p.clip, p.dst);
            // The op's quad among the cut ones: the list keeps their order and leaves out those
            // that touch no pixel.
            for (; next < cut.size() && next < origin.size(); ++next) {
                const auto area = cv.snap(cut[next].destination);
                const auto& s = cut[next].source;
                if (area.x0 != p.dst.x0 || area.y0 != p.dst.y0 || area.x1 != p.dst.x1 || area.y1 != p.dst.y1 ||
                    s.x != p.src.x || s.y != p.src.y || s.width != p.src.width || s.height != p.src.height)
                    continue;
                const auto& u = whole[origin[next]];
                const auto full = cv.snap(u.destination);
                if (full.x0 != area.x0 || full.y0 != area.y0 || full.x1 != area.x1 || full.y1 != area.y1 ||
                    u.source.x != s.x || u.source.y != s.y || u.source.width != s.width ||
                    u.source.height != s.height) {
                    ops += ",\"u\":";
                    numbers(ops, {double(full.x0), double(full.y0), double(full.x1 - full.x0),
                                  double(full.y1 - full.y0), u.source.x, u.source.y, u.source.width,
                                  u.source.height});
                }
                ++next;
                break;
            }
            ops += '}';
        }
    }

    // A label: its glyphs in one text op, then its fills (underline, strikethrough). Shadow and
    // bold copies are not listed: "sh" and the bold flag stand for them.
    void text(std::size_t index, std::size_t from, std::size_t to) {
        std::string glyphs;
        box cut, area;
        float shadow = 0;
        bool cuts = false;
        for (auto i = from; i < to; ++i) {
            const auto& p = rec.ops[i];
            if (p.what != kind::picture || !p.text)
                continue;
            if (p.glyph.shadow > 0) {
                shadow = std::max(shadow, p.glyph.shadow * gs);
                continue;
            }
            if (p.glyph.second)
                continue;
            glyphs += glyphs.empty() ? "[" : ",[";
            glyphs += std::to_string(static_cast<std::uint32_t>(p.glyph.code)) + ',' +
                      std::to_string(p.dst.x0) + ',' + std::to_string(p.dst.y0) + ',' +
                      std::to_string(p.dst.x1 - p.dst.x0) + ',' + std::to_string(pack(p.color)) + ',' +
                      std::to_string(p.glyph.flags) + ']';
            auto reach = p.dst;
            reach.x1 += static_cast<int>(std::ceil(std::fabs(p.shear)));
            cut = p.clip;
            cuts |= !p.clip.covers(reach);
        }
        if (!glyphs.empty()) {
            const auto style = jsonui::detail::label_style(frame.controls[index].properties);
            begin('t', index);
            ops += ",\"face\":";
            esc(ops, style.font);
            ops += ",\"h\":";
            num(ops, 8 * style.size * gs);
            if (shadow > 0) {
                ops += ",\"sh\":";
                num(ops, shadow);
            }
            ops += ",\"g\":[" + glyphs + ']';
            if (cuts && !all)
                ops += ",\"clip\":[" + std::to_string(cut.x0) + ',' + std::to_string(cut.y0) + ',' +
                       std::to_string(cut.x1) + ',' + std::to_string(cut.y1) + ']';
            ops += '}';
        }
        for (auto i = from; i < to; ++i)
            if (rec.ops[i].what != kind::picture)
                solid(rec.ops[i]);
    }

    void write() {
        std::size_t at = 0;
        for (const auto& draw : frame.draws) {
            const auto index = draw.control_index;
            if (index >= frame.controls.size())
                continue;
            const auto from = at;
            while (at < rec.ops.size() && rec.ops[at].control == index)
                ++at;
            const auto& c = frame.controls[index];
            if (draw.kind == jsonui::command_kind::image) {
                const auto* ref = c.properties.Find("texture");
                if (ref && ref->IsString() && !ref->StringOrEmpty().empty() &&
                    !resources.texture(ref->StringOrEmpty(), jsonui::texture_file_system(c.properties)) &&
                    std::ranges::find(not_found, ref->StringOrEmpty()) == not_found.end())
                    not_found.push_back(ref->StringOrEmpty());
                quads(index, from, at);
            } else if (draw.kind == jsonui::command_kind::label) {
                text(index, from, at);
            } else {
                // Its fills and gradients; a picture or text of its own it cannot name.
                bool unnamed = from == at;
                for (auto i = from; i < at; ++i)
                    if (rec.ops[i].what == kind::picture)
                        unnamed = true;
                    else
                        solid(rec.ops[i]);
                if (unnamed)
                    other(index);
            }
        }
        o += "{\"w\":" + std::to_string(std::lround(frame.viewport.width * gs)) +
             ",\"h\":" + std::to_string(std::lround(frame.viewport.height * gs)) + ",\"gs\":";
        num(o, gs);
        o += ",\"tex\":[" + textures + "],\"ops\":[" + ops + "]";
        if (!not_found.empty()) {
            o += ",\"notex\":[";
            for (std::size_t i = 0; i < not_found.size(); ++i) {
                if (i)
                    o += ',';
                esc(o, not_found[i]);
            }
            o += ']';
        }
        o += '}';
    }
};

// Whether the recorded calls are the whole of the rasterizer's painting: they are painted again and
// compared with a normal render. Writes {"differ":pixels,"skipped":ops,"unlisted":pixels}.
inline void check(std::string& o, jsonui::renderer& renderer, const jsonui::frame& frame,
                  const delta_paint::recording& rec, const jsonui::image& scratch,
                  const jsonui::assets& resources, const jsonui::font_system& fonts, float gs) {
    jsonui::render_options options;
    options.gui_scale = gs;
    auto drawn = canvas_of(frame, gs);
    renderer.render_into(drawn, frame, options);
    auto played = canvas_of(frame, gs);
    jsonui::raster::canvas cv{played, 1, {0, 0, played.width, played.height}};
    std::size_t skipped = 0;
    for (const auto& p : rec.ops) {
        const jsonui::raster::irect cut{p.clip.x0, p.clip.y0, p.clip.x1, p.clip.y1};
        const jsonui::rect dst{float(p.dst.x0), float(p.dst.y0), float(p.dst.x1 - p.dst.x0),
                               float(p.dst.y1 - p.dst.y0)};
        const jsonui::raster::rgba from{p.color.r, p.color.g, p.color.b, p.color.a};
        if (p.what == kind::fill) {
            cv.fill(dst, cut, from);
        } else if (p.what == kind::gradient) {
            const auto area = jsonui::raster::intersect({p.dst.x0, p.dst.y0, p.dst.x1, p.dst.y1}, cut);
            const auto& to = p.color2;
            for (int y = area.y0; y < area.y1; ++y)
                for (int x = area.x0; x < area.x1; ++x) {
                    const float t = p.horizontal ? (x - p.dst.x0 + .5f) / std::max(1, p.dst.x1 - p.dst.x0)
                                                 : (y - p.dst.y0 + .5f) / std::max(1, p.dst.y1 - p.dst.y0);
                    jsonui::raster::blend(
                        played.rgba.data() + (std::size_t(y) * played.width + x) * 4,
                        from.r + (to.r - from.r) * t, from.g + (to.g - from.g) * t,
                        from.b + (to.b - from.b) * t, (from.a + (to.a - from.a) * t) * p.opacity);
                }
        } else {
            std::shared_ptr<const jsonui::image> picture;
            const jsonui::image* sampled = nullptr;
            if (p.source >= 0) {
                const auto& source = rec.sources[static_cast<std::size_t>(p.source)];
                picture = resources.pixels(source.ref, source.file_system);
                sampled = picture.get();
            } else {
                for (std::size_t i = 0; i < fonts.page_count() && !sampled; ++i)
                    if (fonts.page(static_cast<int>(i)) == p.image)
                        sampled = p.image;
            }
            if (!sampled) {
                ++skipped;
                continue;
            }
            cv.textured(dst, p.src, *sampled, cut, from, p.bilinear, p.grayscale,
                        static_cast<jsonui::raster::sample_mode>(p.mode), p.shear);
        }
    }
    std::size_t differ = 0, unlisted = 0;
    for (std::size_t i = 0; i < drawn.rgba.size(); i += 4) {
        differ += !std::equal(&drawn.rgba[i], &drawn.rgba[i] + 4, &played.rgba[i]);
        unlisted += (scratch.rgba[i] | scratch.rgba[i + 1] | scratch.rgba[i + 2] | scratch.rgba[i + 3]) != 0;
    }
    o += "{\"differ\":" + std::to_string(differ) + ",\"skipped\":" + std::to_string(skipped) +
         ",\"unlisted\":" + std::to_string(unlisted) + "}";
}

}
