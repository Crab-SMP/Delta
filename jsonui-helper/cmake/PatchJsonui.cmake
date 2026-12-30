# perlin-jsonui with Delta's patches (patches/*.patch) applied to a copy of its sources in the build
# folder. The sources themselves (a fetched clone, or the checkout PERLIN_JSONUI_SOURCE names) stay
# as they are, so a patch is never applied twice: every change starts from them again.
find_package(Git REQUIRED)

function(delta_patch_jsonui source out)
  set(dir ${CMAKE_CURRENT_BINARY_DIR}/perlin-patched)
  set(stage ${dir}-stage)
  file(GLOB_RECURSE files LIST_DIRECTORIES false RELATIVE ${source}
    ${source}/include/* ${source}/src/* ${source}/cmake/*)
  list(APPEND files CMakeLists.txt)
  file(GLOB patches ${CMAKE_CURRENT_SOURCE_DIR}/patches/*.patch)
  list(SORT patches)

  # Configure again when an input changes, and do nothing when none did.
  set(stamp "")
  foreach(file IN LISTS files)
    set_property(DIRECTORY APPEND PROPERTY CMAKE_CONFIGURE_DEPENDS ${source}/${file})
    file(SHA256 ${source}/${file} hash)
    string(APPEND stamp "${file} ${hash}\n")
  endforeach()
  foreach(patch IN LISTS patches)
    set_property(DIRECTORY APPEND PROPERTY CMAKE_CONFIGURE_DEPENDS ${patch})
    file(SHA256 ${patch} hash)
    string(APPEND stamp "${patch} ${hash}\n")
  endforeach()
  set(${out} ${dir} PARENT_SCOPE)
  if(EXISTS ${dir}.stamp AND EXISTS ${dir}/CMakeLists.txt)
    file(READ ${dir}.stamp old)
    if(old STREQUAL stamp)
      return()
    endif()
  endif()
  file(REMOVE ${dir}.stamp)

  file(REMOVE_RECURSE ${stage})
  foreach(file IN LISTS files)
    get_filename_component(parent ${stage}/${file} DIRECTORY)
    file(COPY ${source}/${file} DESTINATION ${parent})
  endforeach()
  foreach(patch IN LISTS patches)
    # GIT_CEILING_DIRECTORIES: inside a repository "git apply" would silently skip the files of a
    # folder of its own. --ignore-whitespace: a checkout may have CRLF line ends.
    execute_process(
      COMMAND ${CMAKE_COMMAND} -E env GIT_CEILING_DIRECTORIES=${CMAKE_CURRENT_BINARY_DIR}
        ${GIT_EXECUTABLE} apply --ignore-whitespace --whitespace=nowarn ${patch}
      WORKING_DIRECTORY ${stage}
      RESULT_VARIABLE result
      ERROR_VARIABLE error)
    if(NOT result EQUAL 0)
      message(FATAL_ERROR "delta-jsonui: ${patch} does not apply to perlin-jsonui in ${source}:\n${error}")
    endif()
  endforeach()
  file(READ ${stage}/src/render/Canvas.hpp canvas)
  if(NOT canvas MATCHES "delta_paint::")
    message(FATAL_ERROR "delta-jsonui: the patches were not applied to ${stage}")
  endif()

  # Only changed files are written, with a new time, so a build recompiles what changed.
  file(GLOB_RECURSE stale LIST_DIRECTORIES false RELATIVE ${dir} ${dir}/*)
  foreach(file IN LISTS files)
    list(REMOVE_ITEM stale ${file})
    set(same FALSE)
    if(EXISTS ${dir}/${file})
      file(SHA256 ${stage}/${file} new)
      file(SHA256 ${dir}/${file} old)
      if(new STREQUAL old)
        set(same TRUE)
      endif()
    endif()
    if(NOT same)
      get_filename_component(parent ${dir}/${file} DIRECTORY)
      file(MAKE_DIRECTORY ${parent})
      file(COPY_FILE ${stage}/${file} ${dir}/${file})
      file(TOUCH ${dir}/${file})
    endif()
  endforeach()
  foreach(file IN LISTS stale)
    file(REMOVE ${dir}/${file})
  endforeach()
  file(REMOVE_RECURSE ${stage})
  file(WRITE ${dir}.stamp "${stamp}")
  message(STATUS "delta-jsonui: patched perlin-jsonui in ${dir}")
endfunction()
