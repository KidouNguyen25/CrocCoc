#include <winrt/Windows.Foundation.h>
#include <winrt/Windows.Services.Store.h>
#include <winrt/base.h>

#include <iostream>

int wmain()
{
    try
    {
        winrt::init_apartment(winrt::apartment_type::multi_threaded);
        auto context = winrt::Windows::Services::Store::StoreContext::GetDefault();
        auto license = context.GetAppLicenseAsync().get();

        if (!license)
        {
            std::wcout << L"{\"state\":\"unavailable\"}\n";
            return 2;
        }

        std::wcout
            << L"{\"state\":\"ok\",\"isActive\":"
            << (license.IsActive() ? L"true" : L"false")
            << L",\"isTrial\":"
            << (license.IsTrial() ? L"true" : L"false")
            << L"}\n";
        return 0;
    }
    catch (const winrt::hresult_error&)
    {
        // Do not leak Store account, identity or platform error details to the
        // WebView. The Go host maps this to a generic unavailable state.
        std::wcout << L"{\"state\":\"unavailable\"}\n";
        return 3;
    }
    catch (...)
    {
        std::wcout << L"{\"state\":\"unavailable\"}\n";
        return 4;
    }
}
