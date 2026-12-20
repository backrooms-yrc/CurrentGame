#include "core/currentgame_provider.hpp"
#include "core/crypto.hpp"
#include <chrono>

namespace cg {
namespace {
constexpr int OP_AUTH = 1;
constexpr int OP_PING = 2;
constexpr int OP_PONG = 3;
constexpr int OP_FORCE_KICK = 4;
constexpr int OP_LIST_ROOMS = 10;
constexpr int OP_ROOM_LIST = 11;
constexpr int OP_CREATE_ROOM = 12;
constexpr int OP_JOIN_ROOM = 13;
constexpr int OP_LEAVE_ROOM = 14;
constexpr int OP_SET_READY = 15;
constexpr int OP_TRANSFER_HOST = 20;
constexpr int OP_MATCHMAKE_JOIN = 21;
constexpr int OP_MATCHMAKE_CANCEL = 22;
constexpr int OP_MATCHMAKE_FOUND = 23;
constexpr int OP_RELAY_DATA = 30;
constexpr int OP_ROOM_SNAPSHOT = 50;
constexpr int OP_PLAYER_JOINED = 51;
constexpr int OP_PLAYER_LEFT = 52;
constexpr int OP_PLAYER_READY_CHANGED = 53;
constexpr int OP_HOST_MIGRATED = 54;
constexpr int OP_ERROR = 99;
} // namespace

CurrentGameProvider::CurrentGameProvider(EventQueue& queue) : queue_(queue) {
    ws_.setOnMessageCallback([this](const ix::WebSocketMessagePtr& msg) {
        on_message(msg);
    });
}

CurrentGameProvider::~CurrentGameProvider() {
    disconnect();
}

void CurrentGameProvider::connect(const nlohmann::json& session, const nlohmann::json& config) {
    disconnect();
    std::string ws_url;
    {
        std::lock_guard<std::mutex> lock(mu_);
        session_ = session;
        config_ = config;
        if (config_.contains("selfhosted") && config_["selfhosted"].is_object()) {
            ws_url = config_["selfhosted"].value("ws_url", "");
        }
    }
    if (ws_url.empty()) {
        queue_.push({"error_occurred", 2002, "missing selfhosted.ws_url", {}});
        return;
    }
    ws_.setUrl(ws_url);
    ws_.enableAutomaticReconnection();
    ws_.setMinWaitBetweenReconnectionRetries(1500);
    ws_.setMaxWaitBetweenReconnectionRetries(10000);
    ws_.start();
}

void CurrentGameProvider::disconnect() {
    stop_heartbeat();
    ws_.disableAutomaticReconnection();
    ws_.stop();
    connected_.store(false);
}

void CurrentGameProvider::list_rooms(const std::string& mode, int limit) {
    send_envelope(OP_LIST_ROOMS, {{"mode", mode}, {"limit", limit}});
}

void CurrentGameProvider::create_room(const nlohmann::json& options) {
    send_envelope(OP_CREATE_ROOM, options);
}

void CurrentGameProvider::join_room(const std::string& room_id, const std::string& password) {
    send_envelope(OP_JOIN_ROOM, {{"room_id", room_id}, {"password", password}});
}

void CurrentGameProvider::leave_room() {
    send_envelope(OP_LEAVE_ROOM, nlohmann::json::object());
}

void CurrentGameProvider::set_ready(bool ready) {
    send_envelope(OP_SET_READY, {{"ready", ready}});
}

void CurrentGameProvider::start_matchmaking(const std::string& mode, int max_players) {
    send_envelope(OP_MATCHMAKE_JOIN, {{"mode", mode}, {"max_players", max_players}});
}

void CurrentGameProvider::cancel_matchmaking() {
    send_envelope(OP_MATCHMAKE_CANCEL, nlohmann::json::object());
}

void CurrentGameProvider::transfer_host(const std::string& target_uid) {
    send_envelope(OP_TRANSFER_HOST, {{"target_uid", target_uid}});
}

void CurrentGameProvider::send_relay(const nlohmann::json& body, const std::string& target, const std::string& channel) {
    send_envelope(OP_RELAY_DATA, {
        {"target", target.empty() ? "all" : target},
        {"channel", channel},
        {"reliable", true},
        {"body", body}
    });
}

void CurrentGameProvider::send_envelope(int op, const nlohmann::json& data) {
    nlohmann::json env = {
        {"op", op},
        {"seq", ++seq_},
        {"ts", unix_now_ms()},
        {"data", data}
    };
    ws_.sendText(env.dump());
}

void CurrentGameProvider::on_message(const ix::WebSocketMessagePtr& msg) {
    if (msg->type == ix::WebSocketMessageType::Open) {
        nlohmann::json auth_payload;
        {
            std::lock_guard<std::mutex> lock(mu_);
            auth_payload = {
                {"token", session_.is_object() ? session_.value("access_token", "") : ""},
                {"game_id", session_.is_object() ? session_.value("game_id", "") : ""}
            };
        }
        send_envelope(OP_AUTH, auth_payload);
        return;
    }
    if (msg->type == ix::WebSocketMessageType::Close) {
        connected_.store(false);
        stop_heartbeat();
        queue_.push({"disconnected", 0, msg->closeInfo.reason, {}});
        return;
    }
    if (msg->type == ix::WebSocketMessageType::Error) {
        queue_.push({"error_occurred", -1, msg->errorInfo.reason, {}});
        return;
    }
    if (msg->type != ix::WebSocketMessageType::Message) return;

    auto env = nlohmann::json::parse(msg->str, nullptr, false);
    if (env.is_discarded() || !env.is_object()) return;

    int op = env.value("op", 0);
    int code = env.value("code", 0);
    std::string emsg = env.value("msg", "");
    nlohmann::json data = env.contains("data") ? env["data"] : nlohmann::json::object();

    switch (op) {
        case OP_AUTH:
            if (code == 0) {
                connected_.store(true);
                int hb = data.value("heartbeat_interval", 10);
                start_heartbeat(hb);
                queue_.push({"connected", 0, "currentgame", data});
            } else {
                queue_.push({"error_occurred", code, emsg, data});
            }
            break;
        case OP_PONG:
            break;
        case OP_FORCE_KICK:
            connected_.store(false);
            ws_.disableAutomaticReconnection();
            queue_.push({"force_kicked", code, emsg, data});
            break;
        case OP_ROOM_LIST:
            queue_.push({"room_list_received", 0, emsg, data});
            break;
        case OP_ROOM_SNAPSHOT:
            if (emsg == "created" || emsg == "joined") {
                queue_.push({"room_joined", 0, emsg, data});
            } else {
                queue_.push({"room_updated", 0, emsg, data});
            }
            break;
        case OP_MATCHMAKE_FOUND:
            queue_.push({"match_found", 0, emsg, data});
            break;
        case OP_LEAVE_ROOM:
            queue_.push({"room_left", 0, emsg, data});
            break;
        case OP_PLAYER_JOINED:
            queue_.push({"player_joined", 0, emsg, data});
            break;
        case OP_PLAYER_LEFT:
            queue_.push({"player_left", 0, emsg, data});
            break;
        case OP_PLAYER_READY_CHANGED:
            queue_.push({"player_ready_changed", 0, emsg, data});
            break;
        case OP_HOST_MIGRATED:
            queue_.push({"host_migrated", 0, emsg, data});
            break;
        case OP_RELAY_DATA:
            queue_.push({"relay_data_received", 0, emsg, data});
            break;
        case OP_ERROR:
            queue_.push({"error_occurred", code, emsg, data});
            break;
        default:
            break;
    }
}

void CurrentGameProvider::start_heartbeat(int interval_sec) {
    stop_heartbeat();
    if (interval_sec < 5) interval_sec = 5;
    stop_hb_.store(false);
    hb_thread_ = std::thread([this, interval_sec]() {
        while (!stop_hb_.load()) {
            for (int i = 0; i < interval_sec * 10 && !stop_hb_.load(); ++i) {
                std::this_thread::sleep_for(std::chrono::milliseconds(100));
            }
            if (!stop_hb_.load() && connected_.load()) {
                send_envelope(OP_PING, nlohmann::json::object());
            }
        }
    });
}

void CurrentGameProvider::stop_heartbeat() {
    stop_hb_.store(true);
    if (hb_thread_.joinable()) {
        hb_thread_.join();
    }
}

} // namespace cg
