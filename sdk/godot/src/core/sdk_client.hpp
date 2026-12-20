#pragma once
#include "core/event_queue.hpp"
#include "core/http_client.hpp"
#include "core/multiplayer_provider.hpp"
#include <memory>
#include <mutex>
#include <string>

namespace cg {

class SdkClient {
public:
    SdkClient();
    ~SdkClient();

    void configure(const HttpConfig& cfg);
    void set_offline_config(const nlohmann::json& cfg);
    void clear_offline_config();

    void register_account(const std::string& username, const std::string& password, const std::string& nickname = "");
    void login_password(const std::string& username, const std::string& password);
    void login_guest(const std::string& device_id, const std::string& nickname = "");
    void login_oauth(const std::string& provider, const std::string& token);
    void refresh_token();
    void fetch_multiplayer_config();
    void validate_rpc(const std::string& action, const nlohmann::json& payload);

    void switch_provider(ProviderKind kind);
    void disconnect();
    void list_rooms(const std::string& mode = "", int limit = 50);
    void create_room(const nlohmann::json& options);
    void join_room(const std::string& room_id, const std::string& password = "");
    void leave_room();
    void set_ready(bool ready);
    void start_matchmaking(const std::string& mode = "default", int max_players = 2);
    void cancel_matchmaking();
    void transfer_host(const std::string& target_uid);
    void send_relay(const nlohmann::json& body, const std::string& target = "all", const std::string& channel = "");

    std::vector<SdkEvent> poll_events(size_t max_count = 128);
    bool is_logged_in() const;
    bool is_mp_connected() const;
    std::string get_uid() const;
    int get_active_provider_kind() const;

private:
    void handle_auth_result(const HttpResult& res);

    mutable std::mutex mu_;
    HttpConfig cfg_;
    HttpClient http_;
    EventQueue queue_;
    nlohmann::json session_;
    nlohmann::json last_config_;
    nlohmann::json offline_config_;
    std::unique_ptr<IMultiplayerProvider> provider_;
};

} // namespace cg
