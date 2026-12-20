#pragma once
#include "core/multiplayer_provider.hpp"
#include <atomic>
#include <mutex>

namespace cg {

/**
 * Photon provider supporting:
 * 1) Real ExitGames Photon Realtime C++ SDK when compiled with -DCG_WITH_PHOTON_SDK=ON
 * 2) Zero-dependency simulated bridge by default so GDScript demos & hot-switching work out of the box.
 */
class PhotonProvider : public IMultiplayerProvider {
public:
    explicit PhotonProvider(EventQueue& queue);
    ~PhotonProvider() override;

    ProviderKind kind() const override { return ProviderKind::Photon; }
    bool is_connected() const override { return connected_.load(); }

    void connect(const nlohmann::json& session, const nlohmann::json& config) override;
    void disconnect() override;
    void list_rooms(const std::string& mode, int limit) override;
    void create_room(const nlohmann::json& options) override;
    void join_room(const std::string& room_id, const std::string& password) override;
    void leave_room() override;
    void set_ready(bool ready) override;
    void start_matchmaking(const std::string& mode, int max_players) override;
    void cancel_matchmaking() override;
    void transfer_host(const std::string& target_uid) override;
    void send_relay(const nlohmann::json& body, const std::string& target, const std::string& channel) override;

private:
    EventQueue& queue_;
    std::atomic<bool> connected_{false};
    std::mutex mu_;
    nlohmann::json session_;
    nlohmann::json current_room_;
    nlohmann::json rooms_ = nlohmann::json::array();
};

} // namespace cg
