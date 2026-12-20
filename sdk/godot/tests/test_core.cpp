#include "core/crypto.hpp"
#include "core/event_queue.hpp"
#include "core/sdk_client.hpp"

#include <cassert>
#include <iostream>
#include <thread>

int main() {
    // 1. SHA-256 RFC vector ("abc")
    auto h = cg::sha256_hex("abc");
    assert(h == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");

    // 2. HMAC-SHA256 RFC 4231 test case #2 ("Jefe" / "what do ya want for nothing?")
    auto mac = cg::hmac_sha256_hex("Jefe", "what do ya want for nothing?");
    assert(mac == "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843");

    // 3. Canonical signature consistency
    auto s1 = cg::compute_request_signature("sec", "post", "/v1/auth/login/guest", "1700000000", "n_12345678", "{}");
    auto s2 = cg::compute_request_signature("sec", "POST", "/v1/auth/login/guest", "1700000000", "n_12345678", "{}");
    assert(s1 == s2 && s1.size() == 64);

    // 4. Thread-safe EventQueue
    cg::EventQueue q;
    std::thread t1([&]() { for (int i = 0; i < 50; ++i) q.push({"ev", i, "a", {}}); });
    std::thread t2([&]() { for (int i = 0; i < 50; ++i) q.push({"ev", i, "b", {}}); });
    t1.join();
    t2.join();
    auto drained = q.drain(200);
    assert(drained.size() == 100);

    // 5. Offline config + Photon simulated provider hot-switch
    cg::SdkClient sdk;
    sdk.set_offline_config({
        {"game_id", "demo_game"},
        {"provider_default", "photon"},
        {"photon", {{"enabled", true}, {"app_id", "sim-app"}, {"region", "asia"}}}
    });
    sdk.fetch_multiplayer_config();
    sdk.switch_provider(cg::ProviderKind::Photon);
    assert(sdk.is_mp_connected());
    sdk.create_room({{"name", "GodotTestRoom"}, {"max_players", 4}});
    auto evs = sdk.poll_events();
    bool saw_room = false;
    for (const auto& ev : evs) {
        if (ev.type == "room_joined" && ev.data.value("name", "") == "GodotTestRoom") {
            saw_room = true;
        }
    }
    assert(saw_room);

    std::cout << "cg_core_tests passed!" << std::endl;
    return 0;
}
