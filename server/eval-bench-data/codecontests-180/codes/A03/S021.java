import java.util.*; 
public class Main{
    public static void main(String [] args){
        Scanner scn = new Scanner(System.in); 
        int t = Integer.parseInt(scn.nextLine()); 
        
        while(t-- > 0){
            int n = Integer.parseInt(scn.nextLine()); 
            String [] parts = scn.nextLine().split(" "); 
            int [] nums = new int[n]; 
            for(int i=0; i<n; i++){
                nums[i] = Integer.parseInt(parts[i]); 
            }
            int ans = 1 + nums[0]; 
            int count = nums[0] == 1? 0 : 1; 
            
            for(int i=1; i<n; i++){
                if(nums[i] == 1){
                    count = 0; 
                    if(nums[i] == nums[i-1]) ans+= 5; 
                    else ans++; 
                }
                else{
                    count++; 
                    if(count == 2){
                        ans = -1; 
                        break; 
                    }
                }
            }
            System.out.println(ans); 
        }
            
    }
}