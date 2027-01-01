# delta-jsonui: Delta's JSON UI layout helper on Perlin's jsonui (MIT, see NOTICE). Built apart from
# Delta's Go code (which stays pure Go) and shipped next to its binaries.
cmake_minimum_required(VERSION 3.25)
project(delta_jsonui CXX)
include(FetchContent)
# Pinned: change only together with a check of the drawn screens (docs/PACKS.md).
# ezchr/jsonui: Perlin's jsonui with Delta's fixes on top (hidden subtrees left unevaluated,
# cached file lookups, filtered small bitmap glyphs), kept as clean commits for upstream.
set(PERLIN_JSONUI_COMMIT 3d297ce74ae19135af448920a1b2f12de3cf45b6)
set(JSONUI_BUILD_TESTS OFF CACHE BOOL "" FORCE)
set(JSONUI_BUILD_TOOLS OFF CACHE BOOL "" FORCE)
set(JSONUI_DOWNLOAD_FONTS OFF CACHE BOOL "" FORCE) # Delta gives it the game's own fonts
# Built from a copy with patches/*.patch applied (cmake/PatchJsonui.cmake): they let the helper
# record what the engine's rasterizer paints (hooks/paint_hooks.hpp).
include(cmake/PatchJsonui.cmake)
if(PERLIN_JSONUI_SOURCE)
  get_filename_component(perlin "${PERLIN_JSONUI_SOURCE}" ABSOLUTE)
else()
  # SOURCE_SUBDIR names nothing: the sources are only fetched here.
  FetchContent_Declare(perlin_jsonui GIT_REPOSITORY https://github.com/ezchr/jsonui.git GIT_TAG ${PERLIN_JSONUI_COMMIT}
    SOURCE_SUBDIR fetch-only)
  FetchContent_MakeAvailable(perlin_jsonui)
  set(perlin ${perlin_jsonui_SOURCE_DIR})
endif()
delta_patch_jsonui(${perlin} patched)
add_subdirectory(${patched} perlin-jsonui)
target_include_directories(jsonui PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/hooks)
add_executable(delta-jsonui main.cpp)
target_link_libraries(delta-jsonui PRIVATE jsonui)
# The helper paints its list again to check it (--check), with the engine's own canvas.
target_include_directories(delta-jsonui PRIVATE hooks ${patched}/src/render)
target_compile_features(delta-jsonui PRIVATE cxx_std_23)
if(NOT MSVC AND NOT DELTA_JSONUI_ZIG)
  target_link_options(delta-jsonui PRIVATE -static-libstdc++ -static-libgcc)
endif()
target_compile_definitions(delta-jsonui PRIVATE PERLIN_JSONUI_COMMIT_STR="${PERLIN_JSONUI_COMMIT}")
