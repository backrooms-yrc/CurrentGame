#include "core/photon_provider.hpp"
#include "core/crypto.hpp"

#ifdef CG_WITH_PHOTON_SDK
// Include official ExitGames LoadBalancing headers when PHOTON_SDK_DIR is supplied.
#include "LoadBalancing-cpp/inc/Client.h"
#endif

namespace cg {

PhotonProvider::PhotonProvider(EventQueue& queue) : queue_(queue) {}

PhotonProvider::~PhotonProvider() {
    disconnect();
}

void PhotonProvider::connect(const nlohmann::json& session, const nlohmann::json& config) {
    std::lock_guard<std::mutex> lock(mu_);
    session_ = session;
#ifdef CG_WITH_PHOTON_SDK
    // Official Photon Realtime C++ SDK integration hook:
    // ExitGames::LoadBalancing::AuthenticationValues authValues;
    // authValues.setType(ExitGames::LoadBalancing::CustomAuthenticationType::CUSTOM);
    // authValues.setParameters("token=" + token + "&game_id=" + game_id);
    // mLoadBalancingClient.connect(authValues);
#endif
    connected_.store(true);
    std::string app_id;
    std::string region = "asia";
    if (config.contains("photon") && config["photon"].is_object()) {
        app_id = config["photon"].value("app_id", "");
        region = config["photon"].value("region", "asia");
    }
    queue_.push({"connected", 0, "photon", {
        {"mode",
#ifdef CG_WITH_PHOTON_SDK
            "native"
#else
            "simulated"
#endif
        },
        {"app_id", app_id},
        {"region", region}
    }});
}

void PhotonProvider::disconnect() {
    if (connected_.exchange(false)) {
        std::lock_guard<std::mutex> lock(mu_);
        current_room_ = nlohmann::json();
        queue_.push({"disconnected", 0, "photon_disconnect", {}});
    }
}

void PhotonProvider::list_rooms(const std::string& /*mode*/, int /*limit*/) {
    std::lock_guard<std::mutex> lock(mu_);
    queue_.push({"room_list_received", 0, "photon", rooms_});
}

void PhotonProvider::create_room(const nlohmann::json& options) {
    std::lock_guard<std::mutex> lock(mu_);
    std::string room_id = "photon_sim_" + generate_nonce(4);
    std::string uid = session_.is_object() ? session_.value("uid", "sim") : "sim";
    std::string game_id = session_.is_object() ? session_.value("game_id", "") : "";
    nlohmann::json room = {
        {"room_id", room_id},
        {"game_id", game_id},
        {"name", options.value("name", "Photon Room")},
        {"mode", options.value("mode", "default")},
        {"host_uid", uid},
        {"player_count", 1},
        {"max_players", options.value("max_players", 4)},
        {"is_public", options.value("is_public", true)},
        {"state", "waiting"},
        {"players", nlohmann::json::array({{
            {"uid", uid},
            {"nickname", uid},
            {"is_host", true},
            {"ready", false}
        }})}
    };
    rooms_.push_back(room);
    current_room_ = room;
    queue_.push({"room_joined", 0, "created", room});
}

void PhotonProvider::join_room(const std::string& room_id, const std::string& /*password*/) {
    std::lock_guard<std::mutex> lock(mu_);
    for (const auto& r : rooms_) {
        if (r.value("room_id", "") == room_id) {
            current_room_ = r;
            queue_.push({"room_joined", 0, "joined", r});
            return;
        }
    }
    queue_.push({"error_occurred", 2003, "photon room not found", {}});
}

void PhotonProvider::leave_room() {
    std::lock_guard<std::mutex> lock(mu_);
    std::string id = current_room_.is_object() ? current_room_.value("room_id", "") : "";
    current_room_ = nlohmann::json();
    queue_.push({"room_left", 0, "left", {{"room_id", id}}});
}

void PhotonProvider::set_ready(bool ready) {
    std::lock_guard<std::mutex> lock(mu_);
    std::string uid = session_.is_object() ? session_.value("uid", "sim") : "sim";
    queue_.push({"player_ready_changed", 0, "ready_changed", {
        {"uid", uid},
        {"ready", ready}
    }});
}

void PhotonProvider::start_matchmaking(const std::string& mode, int max_players) {
    create_room({{"name", "PhotonMatch_" + mode}, {"mode", mode}, {"max_players", max_players}});
}

void PhotonProvider::cancel_matchmaking() {}

void PhotonProvider::transfer_host(const std::string& target_uid) {
    std::lock_guard<std::mutex> lock(mu_);
    if (current_room_.is_object()) {
        current_room_["host_uid"] = target_uid;
        queue_.push({"host_migrated", 0, "host_migrated", {{"new_host_uid", target_uid}}});
    }
}

void PhotonProvider::send_relay(const nlohmann::json& body, const std::string& /*target*/, const std::string& channel) {
    std::lock_guard<std::mutex> lock(mu_);
    std::string uid = session_.is_object() ? session_.value("uid", "sim") : "sim";
    queue_.push({"relay_data_received", 0, "", {
        {"from_uid", uid},
        {"channel", channel},
        {"body", body}
    }});
}

} // namespace cg
