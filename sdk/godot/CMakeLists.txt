cmake_minimum_required(VERSION 3.20)
set(CMAKE_POLICY_VERSION_MINIMUM 3.5)
project(currentgame_godot LANGUAGES C CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_POSITION_INDEPENDENT_CODE ON)

option(CG_BUILD_GDEXTENSION "Build Godot 4.x GDExtension shared library" ON)
option(CG_BUILD_TESTS "Build pure C++ cg_core unit tests" OFF)
option(CG_WITH_PHOTON_SDK "Enable real ExitGames Photon Realtime C++ SDK integration" OFF)
set(PHOTON_SDK_DIR "" CACHE PATH "Path to Photon Realtime C++ SDK root")

include(FetchContent)

# 1. nlohmann/json (MIT)
FetchContent_Declare(
    nlohmann_json
    GIT_REPOSITORY https://github.com/nlohmann/json.git
    GIT_TAG v3.11.3
    GIT_SHALLOW TRUE
)
set(JSON_BuildTests OFF CACHE BOOL "" FORCE)
FetchContent_MakeAvailable(nlohmann_json)

# 2. MbedTLS (Apache-2.0) for cross-platform HTTPS/WSS without OpenSSL hassle on Android/Windows
set(ENABLE_TESTING OFF CACHE BOOL "" FORCE)
set(ENABLE_PROGRAMS OFF CACHE BOOL "" FORCE)
set(MBEDTLS_FATAL_WARNINGS OFF CACHE BOOL "" FORCE)
set(USE_SHARED_MBEDTLS_LIBRARY OFF CACHE BOOL "" FORCE)
set(USE_STATIC_MBEDTLS_LIBRARY ON CACHE BOOL "" FORCE)
FetchContent_Declare(
    mbedtls
    GIT_REPOSITORY https://github.com/Mbed-TLS/mbedtls.git
    GIT_TAG v2.28.9
    GIT_SHALLOW TRUE
)
FetchContent_MakeAvailable(mbedtls)

# 3. IXWebSocket (BSD-3-Clause) - unified cross-platform HTTP/HTTPS + WS/WSS
set(USE_TLS ON CACHE BOOL "" FORCE)
set(USE_MBED_TLS ON CACHE BOOL "" FORCE)
set(USE_OPEN_SSL OFF CACHE BOOL "" FORCE)
set(USE_ZLIB OFF CACHE BOOL "" FORCE)
set(IXWEBSOCKET_INSTALL OFF CACHE BOOL "" FORCE)
list(PREPEND CMAKE_MODULE_PATH "${CMAKE_CURRENT_SOURCE_DIR}/cmake")
set(MBEDTLS_FOUND TRUE)
set(MBEDTLS_INCLUDE_DIRS "${mbedtls_SOURCE_DIR}/include")
set(MBEDTLS_LIBRARY mbedtls)
set(MBEDX509_LIBRARY mbedx509)
set(MBEDCRYPTO_LIBRARY mbedcrypto)
set(MBEDTLS_LIBRARIES mbedtls mbedx509 mbedcrypto)
FetchContent_Declare(
    ixwebsocket
    GIT_REPOSITORY https://github.com/machinezone/IXWebSocket.git
    GIT_TAG v11.4.5
    GIT_SHALLOW TRUE
)
FetchContent_MakeAvailable(ixwebsocket)

# Pure C++ core static library (unit-testable without Godot)
add_library(cg_core STATIC
    src/core/crypto.cpp
    src/core/http_client.cpp
    src/core/currentgame_provider.cpp
    src/core/photon_provider.cpp
    src/core/sdk_client.cpp
)
target_include_directories(cg_core PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/src)
target_link_libraries(cg_core PUBLIC nlohmann_json::nlohmann_json ixwebsocket mbedtls mbedx509 mbedcrypto)

if(WIN32)
    target_compile_definitions(cg_core PUBLIC NOMINMAX WIN32_LEAN_AND_MEAN)
    target_link_libraries(cg_core PUBLIC ws2_32 crypt32 bcrypt)
elseif(UNIX AND NOT APPLE AND NOT ANDROID)
    target_link_libraries(cg_core PUBLIC pthread)
endif()

if(CG_WITH_PHOTON_SDK)
    if(NOT PHOTON_SDK_DIR)
        message(FATAL_ERROR "CG_WITH_PHOTON_SDK=ON requires -DPHOTON_SDK_DIR=<path>")
    endif()
    target_compile_definitions(cg_core PUBLIC CG_WITH_PHOTON_SDK=1)
    target_include_directories(cg_core PUBLIC
        ${PHOTON_SDK_DIR}
        ${PHOTON_SDK_DIR}/Common-cpp/inc
        ${PHOTON_SDK_DIR}/Photon-cpp/inc
        ${PHOTON_SDK_DIR}/LoadBalancing-cpp/inc
    )
endif()

# Unit tests
if(CG_BUILD_TESTS)
    enable_testing()
    add_executable(cg_core_tests tests/test_core.cpp)
    target_link_libraries(cg_core_tests PRIVATE cg_core)
    add_test(NAME cg_core_tests COMMAND cg_core_tests)
endif()

# Godot 4.x GDExtension shared library
if(CG_BUILD_GDEXTENSION)
    FetchContent_Declare(
        godot_cpp
        GIT_REPOSITORY https://github.com/godotengine/godot-cpp.git
        GIT_TAG godot-4.3-stable
        GIT_SHALLOW TRUE
    )
    if(NOT GODOTCPP_TARGET)
        set(GODOTCPP_TARGET "template_release" CACHE STRING "" FORCE)
    endif()
    set(GODOTCPP_ENABLE_TESTING OFF CACHE BOOL "" FORCE)
    FetchContent_MakeAvailable(godot_cpp)

    add_library(currentgame SHARED
        src/gdext/register_types.cpp
        src/gdext/currentgame_client.cpp
        src/gdext/currentgame_node.cpp
    )
    target_include_directories(currentgame PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/src)
    target_link_libraries(currentgame PRIVATE cg_core godot::cpp)
    set_target_properties(currentgame PROPERTIES
        OUTPUT_NAME "currentgame"
        PREFIX "lib"
    )
    if(WIN32)
        set_target_properties(currentgame PROPERTIES PREFIX "")
    endif()
    if(APPLE)
        set_target_properties(currentgame PROPERTIES
            MACOSX_RPATH ON
            INSTALL_NAME_DIR "@rpath"
        )
    endif()
endif()
